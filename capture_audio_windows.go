//go:build windows && !server

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"golang.org/x/sys/windows"
)

type loopbackFormat struct {
	encoding              string
	rate, channels, align int
}

type loopbackResult struct {
	format loopbackFormat
	err    error
}

func startLoopback() (*os.File, loopbackFormat, error) {
	input, output, err := os.Pipe()
	if err != nil {
		return nil, loopbackFormat{}, err
	}
	ready := make(chan loopbackResult, 1)
	go func() {
		defer output.Close()
		captureWindowsAudio(output, ready)
	}()
	select {
	case result := <-ready:
		if result.err != nil {
			_ = input.Close()
			return nil, loopbackFormat{}, fmt.Errorf("Audio Windows indisponible : %w", result.err)
		}
		return input, result.format, nil
	case <-time.After(4 * time.Second):
		_ = input.Close()
		return nil, loopbackFormat{}, errors.New("La sortie audio Windows ne répond pas.")
	}
}

func readLoopbackFormat(wave *wca.WAVEFORMATEX) (loopbackFormat, error) {
	format := loopbackFormat{rate: int(wave.NSamplesPerSec), channels: int(wave.NChannels), align: int(wave.NBlockAlign)}
	tag := wave.WFormatTag
	if tag == 0xfffe && wave.CbSize >= 22 {
		// WAVEFORMATEXTENSIBLE stores the sample subtype GUID at byte 24.
		tag = *(*uint16)(unsafe.Add(unsafe.Pointer(wave), 24))
	}
	switch {
	case tag == 3 && wave.WBitsPerSample == 32:
		format.encoding = "f32le"
	case tag == 1 && wave.WBitsPerSample == 16:
		format.encoding = "s16le"
	case tag == 1 && wave.WBitsPerSample == 24:
		format.encoding = "s24le"
	case tag == 1 && wave.WBitsPerSample == 32:
		format.encoding = "s32le"
	}
	if format.encoding == "" || format.channels < 1 || format.channels > 8 || format.rate < 8000 || format.rate > 384000 ||
		format.align != format.channels*int(wave.WBitsPerSample)/8 {
		return loopbackFormat{}, errors.New("format de la sortie audio incompatible")
	}
	return format, nil
}

func openLoopback() (*wca.IAudioClient, *wca.IAudioCaptureClient, loopbackFormat, error) {
	var enumerator *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, ole.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &enumerator); err != nil {
		return nil, nil, loopbackFormat{}, err
	}
	defer enumerator.Release()
	var device *wca.IMMDevice
	if err := enumerator.GetDefaultAudioEndpoint(wca.ERender, wca.EMultimedia, &device); err != nil {
		return nil, nil, loopbackFormat{}, err
	}
	defer device.Release()
	var client *wca.IAudioClient
	if err := device.Activate(wca.IID_IAudioClient, ole.CLSCTX_ALL, nil, &client); err != nil {
		return nil, nil, loopbackFormat{}, err
	}
	success := false
	defer func() {
		if !success {
			client.Release()
		}
	}()
	var wave *wca.WAVEFORMATEX
	if err := client.GetMixFormat(&wave); err != nil {
		return nil, nil, loopbackFormat{}, err
	}
	defer windows.NewLazySystemDLL("ole32.dll").NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(wave)))
	format, err := readLoopbackFormat(wave)
	if err != nil {
		return nil, nil, loopbackFormat{}, err
	}
	if err = client.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, wca.AUDCLNT_STREAMFLAGS_LOOPBACK, 1000000, 0, wave, nil); err != nil {
		return nil, nil, loopbackFormat{}, err
	}
	var capture *wca.IAudioCaptureClient
	if err = client.GetService(wca.IID_IAudioCaptureClient, &capture); err != nil {
		return nil, nil, loopbackFormat{}, err
	}
	success = true
	return client, capture, format, nil
}

func captureWindowsAudio(output *os.File, ready chan<- loopbackResult) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		var status *ole.OleError
		if !errors.As(err, &status) || status.Code() != 1 {
			ready <- loopbackResult{err: err}
			return
		}
	}
	defer ole.CoUninitialize()
	client, capture, format, err := openLoopback()
	if err != nil {
		ready <- loopbackResult{err: err}
		return
	}
	defer client.Release()
	defer capture.Release()
	if err = client.Start(); err != nil {
		ready <- loopbackResult{err: err}
		return
	}
	defer client.Stop()
	ready <- loopbackResult{format: format}

	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	start := time.Now()
	writtenFrames := 0
	var pending bytes.Buffer
	scratch := make([]byte, format.rate*format.align/5)
	for stamp := range ticker.C {
		for {
			var available uint32
			if err = capture.GetNextPacketSize(&available); err != nil {
				return
			}
			if available == 0 {
				break
			}
			var data *byte
			var frames, flags uint32
			if err = capture.GetBuffer(&data, &frames, &flags, nil, nil); err != nil {
				return
			}
			length := int(frames) * format.align
			if length > len(scratch) {
				_ = capture.ReleaseBuffer(frames)
				return
			}
			if flags&wca.AUDCLNT_BUFFERFLAGS_SILENT != 0 || data == nil {
				clear(scratch[:length])
				pending.Write(scratch[:length])
			} else {
				pending.Write(unsafe.Slice(data, length))
			}
			if err = capture.ReleaseBuffer(frames); err != nil {
				return
			}
		}
		// Loopback can stop supplying packets during silence. Keep the stream clock running.
		frameTarget := int(stamp.Sub(start).Seconds() * float64(format.rate))
		needed := min((frameTarget-writtenFrames)*format.align, len(scratch))
		if needed <= 0 {
			continue
		}
		clear(scratch[:needed])
		copy(scratch[:needed], pending.Next(needed))
		if _, err = output.Write(scratch[:needed]); err != nil {
			return
		}
		writtenFrames += needed / format.align
		maximum := format.rate * format.align / 10
		if excess := pending.Len() - maximum; excess > 0 {
			pending.Next(excess)
		}
	}
}
