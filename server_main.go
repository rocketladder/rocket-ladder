//go:build !windows || server

package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func main() {
	address := flag.String("listen", "127.0.0.1:8765", "adresse d’écoute du serveur communautaire")
	dir := flag.String("data", "data", "dossier des données")
	flag.Parse()
	origin := os.Getenv("RL_PUBLIC_URL")
	store, err := openStore(filepath.Join(*dir, "ladder.json"))
	if err != nil {
		log.Fatal(err)
	}
	api := newAPI(store, false, origin)
	mux := http.NewServeMux()
	api.route(mux)
	server := &http.Server{Addr: *address, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second,
		WriteTimeout: 25 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 32768}
	log.Printf("Rocket Ladder communautaire : %s", *address)
	log.Fatal(server.ListenAndServe())
}
