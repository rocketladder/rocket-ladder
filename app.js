"use strict";
const $=id=>document.getElementById(id);
const esc=value=>String(value??"").replace(/[&<>"']/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c]));
const platforms={epic:"Epic Games",steam:"Steam",psn:"PlayStation",xbl:"Xbox",switch:"Nintendo Switch"};
const view=$("view");
let page="overview", state=null, game={}, selection="2v2", range=0, lfg=false, busy=false, loading=null, registration=false;
let authDraft={email:"",name:""};
const errorText=e=>String(e?.message||e);
const notify=text=>{$("notice").textContent=errorText(text);};
const list=value=>Array.isArray(value)?value:[];
const number=value=>Number.isFinite(Number(value))?Number(value):0;
const clock=sec=>new Date(number(sec)*1000).toLocaleString("fr-FR",{day:"numeric",month:"short",hour:"2-digit",minute:"2-digit"});
const modeName=id=>state?.modes?.find(mode=>mode.id===id)?.name||id;
const opt=(v,text,selected)=>`<option value="${esc(v)}" ${selected?"selected":""}>${esc(text)}</option>`;
const modeOptions=()=>list(state?.modes).map(m=>opt(m.id,m.name,m.id===selection)).join("");
const accountKey=a=>a?.id?`${a.platform}:${a.id}`:"";
let accountFilter="",chatQuery="",replyTo="",clipState={};
const viewedAccount=()=>accountFilter||accountKey(state.profile.game)||"all";
const histories=()=>list(state.history).filter(m=>viewedAccount()==="all"||m.account===viewedAccount());
const accountFilterHTML=()=>`<select id="history-account" class="compact-select" aria-label="Compte de jeu">${opt("all","Tous mes comptes",viewedAccount()==="all")}${list(state.profile.accounts).map(a=>opt(accountKey(a),a.handle,viewedAccount()===accountKey(a))).join("")}</select>`;
const tiers=[[1700,"Légende","#79e7ff"],[1500,"Grand Champion","#ff667a"],[1350,"Champion","#d19aff"],[1200,"Diamant","#79c5ff"],[1050,"Platine","#6cffdf"],[900,"Or","#ffcd65"],[750,"Argent","#d2e0eb"],[-Infinity,"Bronze","#dc9c6c"]];
function rankBadge(elo,played){
 const index=played?tiers.findIndex(([minimum])=>elo>=minimum):-1;
 const [,name,color]=tiers[index]||[0,"Non classé","#9baeb9"];
 const wings=index>=0&&index<3?'<path d="M2 7l4 4v5l-4-4zm20 0-4 4v5l4-4z" fill="currentColor"/>':"";
 const core=index===-1?"":`<path d="M12 6l${index<4?"4 5-4 6-4-6":"3 5-3 5-3-5"}z" fill="currentColor"/>`;
 return `<span class="rank-badge" style="--rank-color:${color}"><svg width="26" height="26" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2l6 4v11l-6 5-6-5V6z" fill="currentColor" fill-opacity=".12" stroke="currentColor"/>${wings}${core}</svg>${name}</span>`;
}
function profileImage(raw){
 return typeof raw==="string"&&/^data:image\/(?:jpeg|gif);base64,[A-Za-z0-9+/=]+$/.test(raw)?esc(raw):"";
}

const heading=(title,desc)=>`<div class="headline"><h1>${title}</h1><p class="sub">${desc}</p></div>`;
const tile=(name,value)=>`<article class="panel"><div class="muted">${name}</div><div class="number">${esc(value)}</div></article>`;
const summ=(a,k)=>a.reduce((total,row)=>total+number(row[k]),0);
const button=(text,action,style="")=>`<button type="button" class="button ${style}" data-action="${action}">${text}</button>`;

function table(headers,rows,renderCells={}){
 if(!rows.length)return '<p class="empty">Aucune donnée pour le moment.</p>';
 return `<table class="table"><thead><tr>${headers.map(h=>`<th>${esc(h)}</th>`).join("")}</tr></thead><tbody>
 ${rows.map(r=>`<tr>${r.map((c,i)=>`<td>${renderCells[i]?renderCells[i](c):esc(c)}</td>`).join("")}</tr>`).join("")}</tbody></table>`;
}
function chart(rows,field,label){
 const data=rows.filter(row=>Number.isFinite(row[field])).slice().sort((a,b)=>a.at-b.at);
 if(!data.length)return '<p class="empty">La courbe apparaîtra après tes premières parties enregistrées.</p>';
 const points=data.slice(-35),values=points.map(row=>row[field]);
 const elo=field==="elo";
 const lower=elo?Math.min(...values)-25:0;
 const upper=Math.max(...values)+(elo?25:0);
 const target=Math.max(1,(upper-lower)/4);
 const power=10**Math.floor(Math.log10(target));
 const step=([1,2,5,10].find(value=>value*power>=target)||10)*power;
 const min=Math.floor(lower/step)*step;
 const max=Math.max(min+step,Math.ceil(upper/step)*step);
 const y=value=>132-(value-min)*108/(max-min);
 const tickCount=Math.round((max-min)/step);
 const coords=points.map((row,i)=>({x:points.length===1?305:56+i*498/(points.length-1),y:y(row[field]),row}));
 const path=coords.map(({x,y},i)=>`${i?"L":"M"}${x.toFixed(2)},${y.toFixed(2)}`).join(" ");
 const start=data.length-points.length+1;
 return `<svg class="chart" viewBox="0 0 590 160" role="img" aria-label="${esc(label)} · ${points.length} point(s), du plus ancien au plus récent">
 ${Array.from({length:tickCount+1},(_,i)=>min+i*step).map(value=>`<line class="gridline" x1="52" x2="564" y1="${y(value)}" y2="${y(value)}"/><text x="44" y="${y(value)+3}" text-anchor="end">${value.toLocaleString("fr-FR")}</text>`).join("")}
 ${points.length>1?`<path class="series" d="${path}"/>`:""}
 ${coords.map(({x,y,row},i)=>`<circle class="dot" cx="${x}" cy="${y}" r="${points.length<6?4:3}"><title>Match ${start+i} · ${esc(clock(row.at))} · ${row[field].toLocaleString("fr-FR")}</title></circle>`).join("")}
 ${points.length===1?`<text x="305" y="151" text-anchor="middle">Match ${start}</text>`:`<text x="56" y="151">Match ${start}</text><text x="554" y="151" text-anchor="end">Match ${data.length}</text>`}
 </svg>`;
}
const titles={"beta-tester":"Bêta testeur"};
const roles={owner:"Direction",admin:"Administrateur",staff:"Modérateur",support:"Assistance technique",player:"Joueur"};
const roleRank={owner:4,admin:3,staff:2,support:1,player:0};
const modRole=()=>roleRank[state?.profile.role]>=2;
const supportRole=()=>roleRank[state?.profile.role]>=1;
const lowerRole=user=>user.id!==state.profile.id&&roleRank[state.profile.role]>roleRank[user.role];
const sanctions={ban:"Bannissement",unban:"Débannissement",mute:"Mise en sourdine",unmute:"Fin de la sourdine",warning:"Avertissement"};
const staffLabels={direction:"Direction",administrator:"Administrateur",developer:"Développeur",support:"Assistance technique",moderation:"Modération"};
const staffBadges=items=>list(items).filter(id=>Object.hasOwn(staffLabels,id)).map(id=>`<span class="staff-label staff-label-${id}">${staffLabels[id]}</span>`).join("");

const customTitleBadge=title=>title?`<span class="staff-title">${esc(title)}</span>`:"";
const titleBadge=title=>Object.hasOwn(titles,title)?`<span class="staff-title title-${title}">${titles[title]}</span>`:"";
let ownerQuery="",ownerMatches=[],staffResetResult=null;
function detectionText(){
 if(game.detectionError)return game.detectionError;
 if(!game.process)return "En attente de Rocket League.";
 if(!game.game?.status||game.game.status==="En attente du flux du jeu")
  return "Jeu ouvert, flux indisponible. Active la détection et redémarre le jeu.";
 const active=state?.profile.game;
 if(active?.id)return `Compte actif · ${active.handle} (${platforms[active.platform]||active.platform})`;
 if(game.game.candidate?.id)return "Joueur détecté. Vérifie le pseudo affiché.";
 if(game.game.status==="Match en cours")return "Données reçues. Aucun joueur Steam ou Epic unique dans une équipe.";
 if(game.game.status==="Match annoncé"||game.game.status==="Événement joueur reçu")
  return "Le jeu envoie des événements, mais pas de statistiques périodiques. Active la détection et relance le jeu.";
 return "Flux connecté, aucun événement de match reçu." ;
}

function updateDetection(){
 const status=$("game-detection-status"), preview=$("game-detection-preview");
 if(!status||!preview)return;
 const message=detectionText();
 if(status.textContent!==message)status.textContent=message;
 const account=game.game?.candidate;
 const key=accountKey(account);
 const label=key&&key!==accountKey(state?.profile.game)?`${account.handle} · ${platforms[account.platform]}`:"";
 const signature=JSON.stringify([key,label]);
 if(preview.dataset.value===signature)return;
 preview.dataset.value=signature;
 preview.innerHTML=label?`<div class="row"><strong>${esc(label)}</strong>
 <button type="button" class="button primary" data-action="confirm-game" data-id="${esc(key)}">C’est mon compte</button></div>`:"";
}

function oauthNotice(message,failed=false){
 const status=$("oauth-feedback");
 if(status){status.textContent=errorText(message);status.classList.toggle("warn",failed);}
 notify(message);
}

function sessionHeader(){
 applyPersonalTheme();
 document.body.dataset.theme=Object.hasOwn(themes,state?.theme)?state.theme:"normal";
 $("location").textContent=state?(document.querySelector(`nav button[data-page="${page}"]`)?.textContent.trim()||"Rocket Ladder"):"Rocket Ladder Studio";
 const savedAvatar=state?.profile.avatar;
 const avatar=profileImage(!packActive()&&savedAvatar?.startsWith("data:image/gif;")?"":savedAvatar);
 $("header-avatar").src=avatar||"logo.png";
 $("session").textContent=state?.profile.name||"Hors connexion";
 $("header-menu").hidden=!state;
 $("staff-tab").hidden=!modRole();
 const light=$("game-light");
 light.classList.toggle("online",!!game.process||game.game?.status==="Match en cours");
 light.querySelector("span").textContent=game.process?(game.game?.status||"Rocket League détecté"):"Rocket League fermé";
}
let recoveryStage=false;
function passwordRecovery(){
 view.innerHTML=`<section class="auth-card auth-recovery form" aria-label="Réinitialisation par le staff">
 <div class="auth-brand"><img src="logo.png" alt=""><div><strong>Rocket Ladder</strong><small>STUDIO</small></div></div>
 <div class="auth-intro"><h2>Choisis ton nouveau mot de passe</h2>
 <p>Entre ton identifiant Rocket Ladder et le code transmis par le staff. Le code expire après 15 minutes.</p></div>
 <form id="reset-confirm" class="form">
 <label>Identifiant Rocket Ladder<input name="id" spellcheck="false" maxlength="80" required></label>
 <label>Code du staff<input name="code" autocomplete="one-time-code" spellcheck="false" maxlength="24" required></label>
 <label>Nouveau mot de passe<input name="password" type="password" minlength="8" maxlength="128" autocomplete="new-password" required></label>
 <label>Confirme ton nouveau mot de passe<input name="repeat" type="password" minlength="8" maxlength="128" autocomplete="new-password" required></label>
 <button class="button primary">Enregistrer mon mot de passe</button></form>
 <div class="row">${button("Retour à la connexion","reset-back")}</div>
 <p id="oauth-feedback" class="muted auth-feedback" role="status" aria-live="polite"></p></section>`;
}
function login(){
 if(recoveryStage){passwordRecovery();return;}
 const signin=!registration;
 view.innerHTML=`<div class="auth-frame">
 <section class="auth-art" aria-label="Rocket Ladder Studio">
 <div class="auth-brand"><img src="logo.png" alt=""><div><strong>Rocket Ladder</strong><small>STUDIO</small></div></div>
 <div class="auth-art-copy"><p class="auth-kicker">ROCKET LEAGUE</p><h1>Ton prochain<br>match commence<br><strong>ici.</strong></h1>
 <p>Tes matchs, ton Elo et ta communauté Rocket League.</p></div></section>
 <section class="auth-card" aria-label="Connexion à Rocket Ladder">
 <div class="auth-tabs" role="group" aria-label="Mode de connexion">
 <button type="button" class="${signin?"active":""}" aria-pressed="${signin}" data-action="auth-signin">Se connecter</button>
 <button type="button" class="${registration?"active":""}" aria-pressed="${registration}" data-action="auth-register">Créer un compte</button></div>
 <div class="auth-intro"><h2>${signin?"Bienvenue":"Crée ton profil"}</h2><p>${signin?"Connecte-toi pour retrouver ta progression.":"Choisis le pseudo qui apparaîtra dans la ligue."}</p></div>
 <form id="login" class="form auth-form">
 ${registration?`<label>Pseudo<input name="name" value="${esc(authDraft.name)}" autocomplete="nickname" minlength="2" maxlength="24" required></label>`:""}
 <label>Adresse e-mail<input name="email" type="email" value="${esc(authDraft.email)}" autocomplete="email" placeholder="toi@exemple.fr" required></label>
 <label>Mot de passe<input name="password" type="password" autocomplete="${signin?"current-password":"new-password"}" minlength="8" maxlength="128" placeholder="8 caractères minimum" required></label>
 <button id="community-signin" class="button primary auth-submit" ${game.community?"":"disabled"}>${signin?"Se connecter":"Créer mon compte"}</button></form>
 ${signin?`<p class="muted">Mot de passe oublié · Bientôt disponible</p>${button("J’ai un code du staff","reset-open","subtle")}`:""}
 <div class="row"><p id="community-state" class="muted" role="status">${esc(communityMessage())}</p>
 <button type="button" class="button subtle" id="community-retry" data-action="check-server" ${game.community||game.communityLoading?"hidden":""}>Réessayer</button></div>
 <p class="auth-hint">Rocket Ladder détecte ton compte de jeu sur ce PC après la configuration dans ton profil.</p>
 <p id="oauth-feedback" class="muted auth-feedback" role="status" aria-live="polite"></p>
 </section></div>`;
}
function communityMessage(){
 if(game.community)return "Communauté Rocket Ladder disponible.";
 if(game.communityLoading)return "Connexion au service Rocket Ladder…";
 return game.communityError||"Service Rocket Ladder indisponible.";
}
function syncCommunityForm(){
 const status=$("community-state"), submit=$("community-signin"), retry=$("community-retry");
 if(status)status.textContent=communityMessage();
 if(submit)submit.disabled=busy||!game.community;
 if(retry)retry.hidden=!!(game.community||game.communityLoading);
}
function saveAuthDraft(){
 const form=$("login");
 if(!form)return;
 const data=new FormData(form);
 authDraft={email:String(data.get("email")||""),name:String(data.get("name")||authDraft.name)};
}
function authLock(locked){
 busy=locked;
 const card=document.querySelector(".auth-card");
 if(card){card.setAttribute("aria-busy",String(locked));card.querySelectorAll("button").forEach(button=>button.disabled=locked);syncCommunityForm();}
}
const themes={normal:"Normal",winter:"Noël",halloween:"Halloween",spring:"Pâques"};
const seasonalArt={
 winter:[["winter.svg","sleigh"],...Array.from({length:8},(_,i)=>["snowflake.svg",`snowflake snowflake-${i+1}`])],
 halloween:[["halloween.svg","pumpkin-patch"],["ghost.svg","ghost ghost-near"],["ghost.svg","ghost ghost-far"]],
 spring:[["eggs.svg","easter-eggs"],["bunny.svg","bunny bunny-near"],["bunny.svg","bunny bunny-far"]]
};
function seasonalScene(theme){
 const art=Object.hasOwn(seasonalArt,theme)?seasonalArt[theme]:null;
 if(!art)return "";
 return `<div class="seasonal-scene scene-${theme}" aria-hidden="true"><div class="seasonal-sparks"></div>
 ${art.map(([file,classes])=>`<img class="${classes}" src="${file}" alt="" draggable="false">`).join("")}</div>`;
}
function overview(){
 const p=state.profile,g=p.game||{},r=p.ratings?.[selection],h=list(state.league_history);
 const event=state.theme&&state.theme!=="normal"?themes[state.theme]:"";
 view.innerHTML=`<section class="dashboard-hero">${seasonalScene(state.theme)}${event?`<span class="event-label">${esc(event)}</span>`:""}
 <h1>Jouer en classé</h1>
 <div>${button(state.match?"Voir mon match":state.queue?"Voir ma file":"Rejoindre la file","dashboard-queue","primary")}</div></section>
 <div class="dashboard-grid section">
 <section class="panel dashboard-panel"><h2>Classement Ladder</h2>
 <div class="row ladder-tabs">${list(state.modes).slice(0,3).map(m=>`<button type="button" class="button ${m.id===selection?"primary":""}" data-action="dashboard-mode" data-mode="${esc(m.id)}">${esc(m.id)}</button>`).join("")}</div>
 <div class="dashboard-rating"><div>${rankBadge(r?.elo,r?.played)}<p><strong class="accent">${number(r?.elo??1000).toLocaleString("fr-FR")}</strong> Elo</p></div>
 ${chart(list(state.progress).filter(v=>v.mode===selection),"elo","Elo Rocket Ladder")}</div></section>
 <section class="panel dashboard-panel form"><h2>Profil Rocket League</h2>
 ${g.id?`<div class="dashboard-account"><strong>${esc(g.handle)}</strong><p class="sub">${esc(platforms[g.platform]||g.platform)}</p></div>
 <div>${button("Voir les statistiques","dashboard-profile")}</div>`:"<p class='sub'>Aucun compte de jeu associé.</p>"}
 ${!g.id?button("Configurer la détection","career-setup","primary"):""}</section></div>
 <section class="panel dashboard-panel section"><div class="row spread"><h2>Matchs récents</h2>${button("Voir l’historique","dashboard-history")}</div>
 ${table(["Mode","Résultat","Score bleu – orange","Date"],h.slice(0,6).map(m=>[modeName(m.mode),m.won?"Victoire":"Défaite",list(m.score).join(" – "),clock(m.at)]),{1:v=>`<span class="match-result ${v==="Victoire"?"win":"loss"}">${esc(v)}</span>`})}</section>`;
}
function history(){
 view.innerHTML=`${heading("Historique","Parties capturées par Rocket Ladder Studio depuis ton PC.")}
 <div class="panel"><div class="row spread"><h2>Parties observées</h2>${accountFilterHTML()}</div>${table(["Date","Mode","Résultat","Buts","Tirs","Arrêts","Passes","Score"],
 histories().slice().reverse().map(m=>[clock(m.at),m.mode,m.won?"Victoire":"Défaite",m.goals,m.shots,m.saves,m.assists,packActive()?m:m.score]),packActive()?{7:m=>`${esc(m.score)} ${packButton("Exporter","pack-match",m.id)}`}:{})}</div>
 <div class="panel section"><h2>Matchs classés Rocket Ladder</h2>
 ${table(["Date","Mode","Résultat","Score bleu – orange","Validation"],list(state.league_history).map(m=>[clock(m.at),modeName(m.mode),m.won?"Victoire":"Défaite",m.score.join(" – "),m.source||"Déclaration des capitaines"]))}</div>`;
}
let statsScope="observed";
let switchingAccount=false;
function careerProfile(){
 const accounts=list(state.profile.accounts);
 const account=accounts.find(a=>accountKey(a)===accountKey(state.profile.game))||accounts[0];
 if(!account)return `<section class="panel section"><h2>Compte de jeu</h2>
  <p class="sub">Associe ton compte avec la détection dans Profil pour afficher tes matchs ici.</p>
  ${button("Ouvrir mon profil","career-setup","primary")}</section>`;
 const key=accountKey(account);
 const matches=list(state.history).filter(match=>match.account===key).sort((a,b)=>a.at-b.at);
 const wins=matches.filter(match=>match.won).length;
 const goals=summ(matches,"goals"),shots=summ(matches,"shots");
 const modes=new Map();
 for(const match of matches){
  const mode=modes.get(match.mode)||{played:0,wins:0,goals:0,saves:0};
  mode.played++;
  mode.wins+=Number(match.won);
  mode.goals+=number(match.goals);
  mode.saves+=number(match.saves);
  modes.set(match.mode,mode);
 }
 return `<section class="panel section"><div class="row spread"><div>
  <h2>${esc(account.handle)}</h2><p class="sub">${esc(platforms[account.platform]||account.platform)}</p></div>
  <label>Compte actif <select id="career-account" class="compact-select" ${switchingAccount?"disabled":""}>${accounts.map(a=>opt(accountKey(a),`${a.handle} · ${platforms[a.platform]||a.platform}`,accountKey(a)===key)).join("")}</select></label></div>
  <p class="muted">Données enregistrées par Rocket Ladder pour ce compte. Les anciennes parties, le MMR et les rangs officiels ne sont pas importés.</p></section>
  <div class="grid four section">${tile("Matchs enregistrés",matches.length)}${tile("Victoires",wins)}${tile("Défaites",matches.length-wins)}${tile("Taux de victoire",matches.length?`${Math.round(wins*100/matches.length)} %`:"—")}
  ${tile("Buts",goals)}${tile("Tirs",shots)}${tile("Passes",summ(matches,"assists"))}${tile("Arrêts",summ(matches,"saves"))}</div>
  <div class="grid two section"><section class="panel"><h2>Score par match</h2>${chart(matches,"score","Score par match")}</section>
  <section class="panel"><h2>Buts par match</h2>${chart(matches,"goals","Buts par match")}</section></div>
  <section class="panel section"><h2>Performances par mode</h2>${table(["Mode","Matchs","Victoires","Buts","Arrêts"],Array.from(modes,([name,m])=>[name,m.played,m.wins,m.goals,m.saves]))}</section>
  <section class="panel section"><h2>Historique du compte</h2>${table(["Date","Mode","Résultat","Buts","Tirs","Arrêts","Passes","Score"],matches.reverse().map(m=>[clock(m.at),m.mode,m.won?"Victoire":"Défaite",m.goals,m.shots,m.saves,m.assists,m.score]))}</section>`;
}
function statistics(){
 const menu=`<div class="row stats-tabs" aria-label="Source des statistiques">
 ${button("Depuis Rocket Ladder","stats-observed",statsScope==="observed"?"primary":"")}
 ${button("Compte Rocket League","stats-career",statsScope==="career"?"primary":"")}</div>`;
 if(statsScope==="career"){
  view.innerHTML=`${heading("Statistiques","Retrouve tes parties et suis ta progression.")}${menu}${careerProfile()}`;
  return;
 }
 const since=range?Date.now()/1000-range*86400:0;
 const h=histories().filter(m=>m.at>=since);
 const shots=summ(h,"shots"),goals=summ(h,"goals"),wins=h.filter(m=>m.won).length;
 view.innerHTML=`${heading("Statistiques","Retrouve tes parties et suis ta progression.")}${menu}
 <div class="row section"><label for="days">Période</label><select class="compact-select" id="days">${[0,7,14,30,90].map(d=>opt(d,d?`${d} jours`:"Depuis le début",d===range)).join("")}</select>${accountFilterHTML()}</div>
 <div class="grid four section">${tile("Parties observées",h.length)}${tile("Victoires",wins)}${tile("Taux de victoire",h.length?`${Math.round(wins*100/h.length)} %`:"—")}${tile("Buts",goals)}
 ${tile("Tirs",shots)}${tile("Conversion",shots?`${Math.round(goals*100/shots)} %`:"—")}${tile("Passes",summ(h,"assists"))}${tile("Arrêts",summ(h,"saves"))}</div>
 <div class="grid two section"><section class="panel"><h2>Score par partie</h2>${chart(h,"score","Score par partie")}</section>
 <section class="panel"><h2>Arrêts par partie</h2>${chart(h,"saves","Arrêts par partie")}</section></div>
 <section class="panel section"><div class="row spread"><h2>Elo Rocket Ladder</h2><select id="mode" class="compact-select" aria-label="Mode classé">${modeOptions()}</select></div>
 <p class="sub">Progression du profil Rocket Ladder pour ce mode.</p>
 ${chart(list(state.progress).filter(v=>v.mode===selection&&v.at>=since),"elo","Elo Rocket Ladder")}</section>
 <section class="panel section"><h2>Matchs observés</h2>
 ${table(["Date","Mode","Résultat","Buts","Tirs","Arrêts","Passes","Score"],h.slice().reverse().map(m=>[clock(m.at),m.mode,m.won?"Victoire":"Défaite",m.goals,m.shots,m.saves,m.assists,m.score]))}</section>`;
}
function live(){
 const g=game.game||{},players=list(g.players);
 view.innerHTML=`${heading("En direct","Ton lobby local et les membres qui ont activé le partage en direct.")}
 <div class="grid two"><section class="panel"><h2>Mon match</h2><p class="sub">${esc(g.status||"En attente de Rocket League")}</p>
 ${players.length?`<div class="score"><span class="blue">${number(g.score?.[0])}</span> – <span class="orange">${number(g.score?.[1])}</span></div>
 ${table(["Équipe","Joueur","Buts","Tirs","Arrêts","Score"],players.map(p=>[p.TeamNum===0?"Bleu":"Orange",p.Name,p.Goals,p.Shots,p.Saves,p.Score]))}`
 :'<p class="empty">Active la Stats API du jeu. Ouvre Profil pour configurer la détection automatique.</p>'}
 <div class="row">${button("Configurer la Stats API","stats-doc")}</div></section>
 <section class="panel"><h2>Joueurs en partie</h2>${table(["Joueur","Mode","Buts","Arrêts"],
 list(state.live_players).map(p=>[p.player.name,p.stats.mode,p.stats.goals,p.stats.saves]))}</section></div>`;
}
function league(){
 const m=state.match,queue=state.queue;
 view.innerHTML=`${heading("Ligue classée","Le classement personnel Rocket Ladder évolue dans les matchs de la communauté.")}
 ${m?`<section class="panel form section"><h2>${esc(modeName(m.mode))} · ${m.status==="disputed"?"Résultat contesté":"Match trouvé"}</h2>
 <p>Lobby <strong class="accent">${esc(m.lobby)}</strong> · Mot de passe <strong class="accent">${esc(m.password)}</strong></p>
 <p class="muted">Créez ou rejoignez le match privé dans Rocket League. Le direct valide le score lorsque les deux équipes transmettent une partie concordante. La saisie manuelle reste disponible.</p>
 <p class="muted">Données de jeu reçues · Bleus ${number(m.evidence_count?.[0])} · Oranges ${number(m.evidence_count?.[1])}</p>
 <form id="result" class="row"><label>Bleus<input name="blue" type="number" min="0" max="99" required></label>
 <label>Oranges<input name="orange" type="number" min="0" max="99" required></label>
 <button class="button primary">Déclarer le score</button></form></section>`:""}
 <div class="grid section">${state.modes.map(p=>`<article class="panel"><div class="row spread"><h3>${esc(p.name)}</h3><span class="chip">${number(state.counts[p.id])}/${p.size*2}</span></div>
 <p class="sub">${number(state.profile.ratings?.[p.id]?.elo??1000)} Elo</p>
 <div class="section"><button class="button ${queue===p.id?"":"primary"}" data-action="${queue===p.id?"leave":"queue"}" data-mode="${esc(p.id)}" ${m?"disabled":""}>${queue===p.id?"Quitter la file":"Rechercher"}</button></div></article>`).join("")}</div>
 <div class="panel section"><div class="row spread"><h2>Top Rocket Ladder</h2><select id="mode" class="compact-select">${modeOptions()}</select></div>
 ${table(["Place","Joueur","Rang","Elo","Matchs","Victoires"],list(state.leaderboards?.[selection]).map((v,i)=>[i+1,v.user,v,v.elo,v.played,v.wins]),{1:u=>`${esc(u.name)} ${staffBadges(u.staff_badges)} ${packBadge(u.founder)}`,2:v=>rankBadge(v.elo,v.played)})}
 <p class="sub">Classement des joueurs inscrits sur ce serveur Rocket Ladder.</p></div>`;
}
let socialQuery="", socialPeer="", socialData={}, socialGeneration=0, socialLoading=false;
let inboxState=null, inboxLoading=false, inboxEpoch=0, inboxNoticeTimer=0;
let readThread="", readBusy=false, typingPeer="", typingTimer=0, lastTyping=0;
function unreadFor(id){return list(inboxState?.threads).find(t=>t.id===id)?.unread||0;}
function paintInbox(){
 const badge=$("inbox-badge");
 const requests=list(inboxState?.requests).length;
 const messages=list(inboxState?.threads).reduce((sum,t)=>sum+number(t.unread),0);
 badge.hidden=!state||requests+messages===0;
 badge.textContent=requests+messages>99?"99+":String(requests+messages);
 badge.setAttribute("aria-label",`${requests} demande(s) d’ami, ${messages} message(s) non lu(s)`);
}
async function loadInbox(){
 if(!state||inboxLoading)return;
 const epoch=inboxEpoch, user=state.profile.id;
 inboxLoading=true;
 try{
  const result=await window.ladderInbox();
  if(epoch!==inboxEpoch||state?.profile.id!==user)return;
  if(inboxState){
   const oldRequests=new Set(list(inboxState.requests).map(u=>u.id));
   const previous=new Map(list(inboxState.threads).map(t=>[t.id,t]));
   const requests=list(result.requests).filter(u=>!oldRequests.has(u.id));
   const threads=list(result.threads).filter(t=>{
    const old=previous.get(t.id);
    return !(page==="friends"&&socialPeer===t.id&&document.hasFocus()&&!document.hidden) &&
     (!old||old.last!==t.last||old.at!==t.at);
   });
   const messages=[];
   if(requests.length)messages.push(requests.length===1?`Demande d’ami de ${requests[0].name}.`:`${requests.length} nouvelles demandes d’ami.`);
   if(threads.length)messages.push(threads.length===1?`Nouveau message de ${threads[0].name}.`:"Nouveaux messages privés.");
   if(messages.length){
    const notice=$("social-notice");
    notice.textContent=messages.join(" ");
    notice.hidden=false;
    clearTimeout(inboxNoticeTimer);
    inboxNoticeTimer=setTimeout(()=>{notice.hidden=true;},5500);
   }
  }
  const changed=JSON.stringify(inboxState)!==JSON.stringify(result);
  inboxState=result;
  paintInbox();
  if(changed&&page==="friends")paintSocial();
 }catch{}finally{inboxLoading=false;}
}
function stopTyping(){
 clearTimeout(typingTimer);
 if(typingPeer)window.ladderTyping(typingPeer,false).catch(()=>{});
 typingPeer="";
 lastTyping=0;
}
function presenceDot(online){
 return `<span class="presence-dot ${online?"is-online":""}" aria-hidden="true"></span>`;
}
function privateMessage(message,peer){
 const mine=message.from===state.profile.id, author=mine?state.profile:peer;
 const avatar=profileImage(author.avatar)||"logo.png";
 return `<article class="private-bubble ${mine?"mine":""}"><img class="message-avatar" src="${avatar}" alt="">
 <div><div class="message-byline"><strong>${esc(author.name)}</strong><small>${esc(clock(message.at))}</small></div><p>${esc(message.text)}</p></div></article>`;
}
function socialButton(label,action,user){
 return `<button type="button" class="button subtle" data-action="${action}" data-id="${esc(user.id)}">${label}</button>`;
}
let playerCard=null, profileFrom="friends", profileRequest=0;
function profileLink(id,name){
 return `<button type="button" class="profile-link" data-action="open-public-profile" data-id="${esc(id)}">${esc(name)}</button>`;
}
async function openPublicProfile(id){
 if(!id)return;
 if(id===state.profile.id){page="profile";render();return;}
 const from=page, request=++profileRequest;
 try{
  const loaded=await window.ladderPublicProfile(id);
  if(request!==profileRequest||page!==from||!state)return;
  profileFrom=from==="publicProfile"?profileFrom:from;
  playerCard=loaded;page="publicProfile";render();
 }catch(e){if(request===profileRequest)notify(e);}
}
function publicProfile(){
 if(!playerCard){page=profileFrom;render();return;}
 const p=playerCard,u=p.user,avatar=profileImage(p.avatar),banner=profileImage(p.banner);
 const title=titleBadge(u.title)+customTitleBadge(u.custom_title), packTitle=p.founder_title==="pioneer"?packTitles.pioneer:"";
 const commands=p.relation==="friend"?socialButton("Écrire un message","public-message",u):
  p.relation==="incoming"?socialButton("Accepter la demande","public-accept",u):
  p.relation==="outgoing"?'<span class="chip">Demande envoyée</span>':socialButton("Ajouter en ami","public-request",u);
 view.innerHTML=`<div class="row section">${button("Retour","public-back")}</div>
 <section class="profile-hero pack-banner" data-pack-style="${esc(p.banner_style||"")}">${banner?`<img class="profile-banner" src="${banner}" alt="">`:""}
 <div class="pack-banner-corners" aria-hidden="true">${["tl","tr","bl","br"].map(pos=>decorMark(p.banner_style,`pack-banner-motif pos-${pos}`)).join("")}</div>
 <div class="profile-front"><div class="pack-avatar-holder" data-pack-style="${esc(p.avatar_style||"")}">
 ${avatar?`<img class="profile-avatar" src="${avatar}" alt="">`:`<div class="profile-avatar initial">${esc(u.name.slice(0,1).toUpperCase())}</div>`}
 ${decorMark(p.avatar_style,"pack-avatar-motif")}</div>
 <div><div class="row"><h1>${esc(u.name)}</h1>${staffBadges(u.staff_badges)}${packBadge(u.founder)}</div>
 ${u.founder?`<p class="sub">${esc(packStatus(p.pack_plan,p.pack_expires_at,true))}</p>`:""}
 <p class="sub">ID Rocket Ladder <code>${esc(u.id)}</code></p>
 ${title||packTitle?`<div class="profile-titles"><span class="profile-titles-label">Titre</span>${title}${packTitle?`<span class="staff-title pack-title">${esc(packTitle)}</span>`:""}</div>`:""}
 <div class="row section">${commands}</div></div></div></section>
 <section class="panel section"><h2>Ligues Rocket Ladder</h2>
 ${table(["Mode","Rang","Elo"],list(state.modes).map(m=>{const r=p.ratings?.[m.id];return [m.name,r,r?.elo??1000];}),{1:r=>rankBadge(r?.elo,r?.played)})}</section>`;
}
function socialName(user){
 return `${profileLink(user.id,user.name)} ${staffBadges(user.staff_badges)} ${packBadge(user.founder)}`;
}
function socialMember(user,buttons,status=""){
 return `<div class="social-member row spread"><div><strong>${socialName(user)}</strong><p class="muted">ID <code>${esc(user.id)}</code></p>${status?`<p class="muted">${status}</p>`:""}</div><div class="row">${buttons}</div></div>`;
}
function friends(){
 view.innerHTML=`${heading("Amis","Retrouve les joueurs de ta communauté et discute en privé.")}
 <div id="social-local" class="panel section" hidden>En mode local, seuls les profils de cette installation apparaissent. Sur un serveur communautaire, tu peux retrouver les joueurs connectés à ce même serveur.</div>
 <div class="social-grid section">
 <div class="form"><section class="panel form"><h2>Rechercher un joueur</h2>
 <form id="social-search" class="row"><input name="query" type="search" aria-label="Pseudo ou identifiant du joueur" minlength="2" maxlength="40" value="${esc(socialQuery)}" placeholder="Pseudo ou identifiant Rocket Ladder" required><button class="button">Rechercher</button></form>
 <div id="social-results"></div></section>
 <section class="panel"><div class="row spread"><h2>Demandes d’amis</h2><span id="social-count" class="chip">0</span></div><div id="social-requests"></div></section>
 <section class="panel form"><h2>Mes amis</h2><div id="social-friends"></div>
 <label class="check"><input id="social-share" type="checkbox" ${socialData.share_game?"checked":""}>Partager mon statut Rocket League avec mes amis</label>
 <details><summary>Comptes bloqués</summary><div id="social-blocked"></div></details></section></div>
 <section class="panel form"><h2 id="social-peer-title">Messages privés</h2><div class="private-messages" id="social-thread" aria-live="polite"></div>
 <p id="social-typing" class="muted social-typing" role="status"></p>
 <form id="social-message" class="form" hidden><label>Message<textarea name="text" maxlength="1000" required></textarea></label><div><button class="button primary">Envoyer</button></div></form></section></div>`;
 paintSocial();
 loadSocial();
}

function paintSocial(){
 if(page!=="friends"||!$("social-friends"))return;
 const accepted=list(socialData.friends);
 $("social-local").hidden=!socialData.local;
 $("social-share").checked=!!socialData.share_game;
 $("social-count").textContent=String(list(socialData.incoming).length);
 $("social-results").innerHTML=socialQuery?(list(socialData.results).map(u=>socialMember(u,socialButton("Ajouter","friend-request",u))).join("")||'<p class="muted">Aucun joueur disponible.</p>'):"";
 $("social-requests").innerHTML=list(socialData.incoming).map(u=>socialMember(u,
  socialButton("Accepter","friend-accept",u)+socialButton("Refuser","friend-remove",u)+socialButton("Bloquer","friend-block",u),"Demande reçue")).join("")
  +list(socialData.outgoing).map(u=>socialMember(u,socialButton("Annuler","friend-remove",u),"Demande envoyée")).join("")||'<p class="muted">Aucune demande en attente.</p>';
 $("social-friends").innerHTML=accepted.map(f=>socialMember(f.user,
  socialButton(unreadFor(f.user.id)?`Message (${unreadFor(f.user.id)})`:"Message","friend-open",f.user)+socialButton("Retirer","friend-remove",f.user)+socialButton("Bloquer","friend-block",f.user),
  presenceDot(f.online)+(f.game==="match"?"En match Rocket League":f.game==="open"?"Rocket League ouvert":f.online?"En ligne sur Rocket Ladder":"Hors ligne"))).join("")||'<p class="muted">Aucun ami ajouté.</p>';
 $("social-blocked").innerHTML=list(socialData.blocked).map(u=>socialMember(u,socialButton("Débloquer","friend-unblock",u))).join("")||'<p class="muted">Aucun compte bloqué.</p>';
 const peer=accepted.find(f=>f.user.id===socialPeer);
 if(!peer){
  $("social-peer-title").textContent="Messages privés";
  $("social-thread").innerHTML='<p class="muted">Choisis un ami pour ouvrir la conversation.</p>';
  $("social-message").hidden=true;
  $("social-typing").textContent="";
  return;
 }
 $("social-peer-title").innerHTML=presenceDot(peer.online)+esc(peer.user.name);
 $("social-peer-title").title=peer.online?"En ligne sur Rocket Ladder":"Hors ligne";
 $("social-message").hidden=false;
}
async function loadSocial(){
 if(page!=="friends"||!state||socialLoading)return;
 socialLoading=true;
 const user=state.profile.id, generation=socialGeneration;
 try{
  const result=await window.ladderSocial(socialQuery,"");
  if(page!=="friends"||state?.profile.id!==user||generation!==socialGeneration)return;
  socialData=result;
  paintSocial();
  if(!list(result.friends).some(friend=>friend.user.id===socialPeer)){socialPeer="";return;}
  const peer=socialPeer;
  const data=await window.ladderSocial("",peer);
  if(page!=="friends"||state?.profile.id!==user||peer!==socialPeer||generation!==socialGeneration)return;
  const thread=$("social-thread");
  const participant=list(result.friends).find(f=>f.user.id===peer).user;
  const messages=list(data.messages);
  const content=messages.map(m=>privateMessage(m,{name:data.name||participant.name,avatar:data.avatar})).join("")||'<p class="muted">Commence la conversation.</p>';
  if(thread.innerHTML!==content){thread.innerHTML=content;thread.scrollTop=thread.scrollHeight;}
  const indicator=data.typing?`${participant.name} est en train d’écrire…`:"";
  if($("social-typing").textContent!==indicator)$("social-typing").textContent=indicator;
  const last=messages.at(-1), mark=last?`${peer}:${last.id}:${last.at}`:"";
  if(last?.id&&mark!==readThread&&messages.some(m=>m.from===peer&&m.id>number(data.read))&&!readBusy&&document.hasFocus()&&!document.hidden){
   readBusy=true;
   const epoch=inboxEpoch;
   window.ladderAction({action:"direct-read",user:peer,messageID:last.id})
    .then(()=>{if(epoch===inboxEpoch){readThread=mark;loadInbox();}})
    .catch(()=>{}).finally(()=>{readBusy=false;});
  }
 }catch(e){if(page==="friends"&&generation===socialGeneration)notify(e);}
 finally{
  socialLoading=false;
  if(page==="friends"&&generation!==socialGeneration)loadSocial();
 }
}
function reloadSocial(){socialGeneration++;return loadSocial();}
function filteredMessages(){
 const elo=number(state.profile.ratings?.[selection]?.elo??1000);
 return list(state.messages).filter(m=>(lfg?m.kind==="lfg"&&m.mode===selection&&Math.abs(m.elo-elo)<=200:m.kind==="chat")
    &&(!chatQuery||[m.author,m.text].join(" ").toLowerCase().includes(chatQuery.toLowerCase()))).slice(-60).reverse();
}
const chatAvatars=new Map(), pendingAvatars=new Set();
function refreshChatAvatars(messages){
 for(const id of new Set(messages.map(m=>m.user))){
  if(chatAvatars.get(id)?.until>Date.now()||pendingAvatars.has(id))continue;
  if(pendingAvatars.size>=3)break;
  const epoch=inboxEpoch;
  pendingAvatars.add(id);
  window.ladderPublicProfile(id)
   .then(profile=>{if(epoch===inboxEpoch)chatAvatars.set(id,{avatar:profile.avatar,until:Date.now()+(profile.user?.founder?15000:120000)});})
   .catch(()=>{if(epoch===inboxEpoch)chatAvatars.set(id,{avatar:"",until:Date.now()+30000});})
   .finally(()=>{
    pendingAvatars.delete(id);
    if(epoch===inboxEpoch&&page==="community"&&state){
     const visible=filteredMessages();
     const src=profileImage(chatAvatars.get(id)?.avatar)||"logo.png";
     document.querySelectorAll("#community-messages .message-avatar").forEach(img=>{
      if(img.dataset.author===id)img.src=src;
     });
     refreshChatAvatars(visible);
    }
   });
 }
}
function updateChat(){
 const messages=filteredMessages();
 if($("community-messages")){
  $("community-messages").innerHTML=communityMessages(messages);
  refreshChatAvatars(messages);
 }
 const target=list(state.messages).find(m=>m.id===replyTo);
 if($("replying"))$("replying").innerHTML=target?`<span>Réponse à <strong>${esc(target.author)}</strong></span> ${button("Annuler","clear-reply")}`:"";
}
function community(){
 const elo=number(state.profile.ratings?.[selection]?.elo??1000);
 view.innerHTML=`${heading("Communauté","Discute, réponds à un joueur ou trouve des coéquipiers dans ton Elo.")}
 <div class="panel chatbox"><div class="row spread"><div class="row">${button("Discussions","chat",lfg?"":"primary")}${button("Recherche de mates","mates",lfg?"primary":"")}</div>
 ${lfg?`<select id="mode" class="compact-select">${modeOptions()}</select>`:""}</div>
 <div class="row section"><input id="chat-search" type="search" placeholder="Chercher un joueur ou un mot" value="${esc(chatQuery)}">
 ${lfg?`<span class="chip">±200 Elo autour de ${elo}</span>`:""}</div>
 <div id="community-messages" class="messages section"></div>
 <form id="message" class="form composer"><div id="replying" class="row muted"></div><label>${lfg?"Ton annonce":"Message"}<textarea name="text" maxlength="300" required></textarea></label>
 <div><button class="button primary">${lfg?"Publier mon annonce":"Envoyer"}</button></div></form></div>`;
 updateChat();
}
function communityMessages(messages){
 if(!messages.length)return '<p class="empty">Aucun message trouvé.</p>';
 const source=list(state.messages);
 return messages.map(m=>{
   const cited=m.reply?source.find(v=>v.id===m.reply):null;
   return `<article class="message chat-message"><img class="message-avatar" data-author="${esc(m.user)}" src="${profileImage(chatAvatars.get(m.user)?.avatar)||"logo.png"}" alt=""><div class="message-body">
   <div class="row spread"><strong>${profileLink(m.user,m.author)} ${staffBadges(state.chat_staff?.[m.user])} ${packBadge(state.chat_founders?.[m.user])} ${lfg?`<span class="chip">${number(m.elo)} Elo</span>`:""}</strong>
   <span class="muted">${esc(clock(m.at))}</span></div>
   ${cited?`<div class="quote">${esc(cited.author)} · ${esc(cited.text.slice(0,100))}</div>`:""}<p>${esc(m.text)}</p>
   <div class="row">${!lfg?`<button class="button subtle" data-action="reply-chat" data-id="${esc(m.id)}">Répondre</button>`:""}
   ${modRole()?`<button class="button subtle" data-action="delete" data-id="${esc(m.id)}">Supprimer</button>`:""}</div></div></article>`;
 }).join("");
}
let choosingClipKey=false, savingClipKey=false;
async function loadClips(force=false){
 try{const next=await window.ladderClipState();if(force||JSON.stringify(next)!==JSON.stringify(clipState)){clipState=next;if(page==="clips"&&state&&!choosingClipKey&&!savingClipKey)clips();}}
 catch(e){notify(e);}
}
function clips(){
 const stateCap=clipState,files=list(stateCap.clips);
 view.innerHTML=`${heading("Studio de clips","Tampon vidéo Rocket Ladder pour les 30 dernières secondes de jeu.")}
 <div class="grid two"><section class="panel form capture"><h2>Capture de Rocket League</h2>
 <p class="sub">${esc(stateCap.status||"Capture arrêtée")}</p>
 <p class="muted">${stateCap.encoder?(stateCap.running?`Capture active · ${esc(stateCap.quality)}`:"Capture automatique à l’ouverture du jeu."):"Installe FFmpeg et relance Rocket Ladder."}</p>
 <div class="row"><button type="button" class="button primary" data-action="clip-save" ${!stateCap.running||stateCap.busy?"disabled":""}>${stateCap.busy?"Export du clip…":"Sauvegarder le clip"}</button></div>
 <div class="row"><strong>Touche du clip</strong><kbd>${esc(stateCap.key||"F8")}</kbd>
 <button type="button" class="button" id="clip-key" data-action="choose-clip-key" aria-pressed="${choosingClipKey}">${choosingClipKey?"Appuie sur une touche…":"Modifier la touche"}</button></div>
 <p class="muted">${choosingClipKey?"Choisis une lettre, un chiffre ou F1–F12. Échap pour annuler.":"Appuie une fois pour sauvegarder les secondes déjà capturées. Un son confirme l’enregistrement."}</p>
 <p class="sub">Capture vidéo de la fenêtre du jeu, sans audio. Ouvre Rocket League en mode fenêtré ou sans bordure.</p>
 </section><section class="panel"><div class="row spread"><h2>Mes clips</h2>${button("Ouvrir le dossier","clip-folder")}</div>
 ${files.length?files.map(clip=>`<div class="clip-file row spread"><span>${esc(clock(clip.at))} · ${(number(clip.size)/1048576).toFixed(1)} Mo</span>
 <button class="button" data-action="clip-open" data-id="${esc(clip.name)}">Lire</button>${packActive()?`<span class="row">${packButton(list(state.profile.founder.clips).includes(clip.name)?"Désépingler":"Épingler","pack-pin",clip.name)}${packButton("Intro","pack-intro",clip.name)}${packButton("Outro","pack-outro",clip.name)}</span>`:""}</div>`).join(""):'<p class="empty">Tes clips apparaîtront ici.</p>'}
 </section></div>`;
}
const packStyles={"":"Standard",moon:"MOON",cyan:"Cyan électrique",chrome:"Chrome rose",gold:"Noir et or",winter:"Noël",halloween:"Halloween",spring:"Pâques"};
const packTitles={"":"Aucun",pioneer:"Pionnier Rocket Ladder"};
const packActive=()=>{
 const pack=state?.profile.founder;
 return !!pack?.active&&(!pack.expires_at||pack.expires_at>Date.now()/1000);
};
const packManager=()=>["owner","admin"].includes(state?.profile.role);
const packBadge=active=>active?`<span class="pack-badge" title="Pack Fondateur" role="img" aria-label="Pack Fondateur">
 <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 1.8 21 7v10l-9 5.2L3 17V7z" fill="#302218" stroke="#f6ca7d" stroke-width="1.5"/><path d="M12 5l1.8 4.8 5 .4-3.8 3.2 1.2 4.8-4.2-2.7-4.2 2.7L9 13.4l-3.8-3.2 5-.4z" fill="#ffdd91"/></svg></span>`:"";
const decorMotifs={
 moon:'<path d="M26 10a13 13 0 1 0 9 20A15 15 0 0 1 26 10Z"/><path d="M39 9v8m-4-4h8M15 5v4m-2-2h4" fill="none" stroke="currentColor" stroke-width="1.5"/>',
 cyan:'<path d="M28 4 11 25h11l-2 17 17-22H26z"/><path d="M8 31h5m21-18h7" fill="none" stroke="currentColor" stroke-width="2"/>',
 chrome:'<path d="M24 5 38 22 24 40 10 22z"/><path d="m24 13 8 9-8 9-8-9z" fill="#182034"/>',
 gold:'<path d="m8 15 9 7 7-14 7 14 9-7-4 18H12z"/><path d="M13 38h22" stroke="currentColor" stroke-width="2"/>',
 winter:'<path d="M24 5v34M9 14l30 17M9 31l30-17m-20-4 5 5 5-5m-10 24 5-5 5 5M9 20l7-1-2-7m20 21-2-7 7-1M9 25l7 1-2 7m20-21-2 7 7 1" stroke="currentColor" fill="none" stroke-width="2.1" stroke-linecap="round"/>',
 halloween:'<path d="M10 28C5 12 16 11 24 16c8-5 19-4 14 12-4 11-24 11-28 0Z"/><path d="M23 17V9l6-3" stroke="currentColor" fill="none" stroke-width="2"/><path d="m15 23 5-3 2 6zm18 0-5-3-2 6zM17 29l14 1-7 4z" fill="#251329"/>',
 spring:'<path d="M24 19c-10-15-17-4-9 3-13 3-6 15 6 8 4 14 16 8 12-3 13-7 5-17-5-10-1-7-7-7-4 2z"/><circle cx="24" cy="24" r="3" fill="#251e35"/>'
};
function decorMark(style,classes){
 const art=Object.hasOwn(decorMotifs,style)&&decorMotifs[style];
 return art?`<svg class="${classes}" viewBox="0 0 48 48" fill="currentColor" aria-hidden="true">${art}</svg>`:"";
}
function applyPersonalTheme(){
 const pack=state?.profile.founder;
 const style=packActive()&&Object.hasOwn(decorMotifs,pack.page)?pack.page:"";
 if((document.body.dataset.personalTheme||"")===style)return;
 document.body.dataset.personalTheme=style;
 const art=$("personal-art");
 if(art)art.innerHTML=style?["a","b","c","d","e","f"].map(pos=>decorMark(style,`personal-motif pos-${pos}`)).join(""):"";
}

const packOpts=(items,selected)=>Object.entries(items).map(([id,label])=>opt(id,label,(selected||"")===id)).join("");
const packNumber=f=>`#${String(f.number).padStart(3,"0")}`;
const packButton=(text,action,id)=>`<button type="button" class="button subtle" data-action="${action}" data-id="${esc(id)}">${text}</button>`;
const paidPackPlans={"1m":"1 mois","3m":"3 mois","1y":"1 an"};
const allPackPlans={...paidPackPlans,lifetime:"À vie"};
const packDrafts=new Map();
let lastCardPath="";
function packStatus(plan,expires,active){
 if(!active)return expires&&expires<=Date.now()/1000?"Expiré":"Inactif";
 if(expires)return `${allPackPlans[plan]||"Pack actif"} · ${packTime(expires)} · jusqu’au ${clock(expires)}`;
 return plan==="lifetime"?"À vie":"Actif · Sans échéance définie";
}
let renewalDismissed="", renewalOpened="", lastExpiryNotice="";
function renewalKey(p){return `${p.id}:${p.founder?.expires_at||0}`;}
function renewalWasDeclined(key){
 if(renewalDismissed===key)return true;
 try{return localStorage.getItem("rocket-ladder:renewal-declined")===key;}catch{return false;}
}
function paintRenewalBanner(){
 const p=state?.profile, expires=p?.founder?.expires_at;
 $("pack-renewal-banner").hidden=!(expires&&expires<=Date.now()/1000&&page!=="profile"&&
  renewalOpened!==renewalKey(p)&&!renewalWasDeclined(renewalKey(p)));
}
function declineRenewal(){
 renewalDismissed=renewalKey(state.profile);
 renewalOpened="";
 try{localStorage.setItem("rocket-ladder:renewal-declined",renewalDismissed);}catch{}
}
$("pack-renew-yes").addEventListener("click",()=>{
 if(!state)return;
 renewalOpened=renewalKey(state.profile);
 page="profile";
 render();
});
$("pack-renew-no").addEventListener("click",()=>{
 if(!state)return;
 declineRenewal();
 paintRenewalBanner();
});
function packTime(expires){
 const seconds=Math.max(0,expires-Math.floor(Date.now()/1000));
 if(!seconds)return "Expiré";
 const minutes=Math.ceil(seconds/60),days=Math.floor(minutes/1440),hours=Math.floor(minutes/60)%24;
 return days?`${days} j ${hours} h restantes`:hours?`${hours} h ${minutes%60} min restantes`:`${minutes} min restantes`;
}
function packPayments(){
 const links=Object.entries(paidPackPlans).filter(([plan])=>state.pack_payments?.[plan]);
 return links.length?`<div class="row">${links.map(([plan,label])=>packButton(label+" · PayPal","pack-paypal",plan)).join("")}</div>
 <p class="muted">L’équipe active la durée choisie après vérification du paiement.</p>`
 :'<p class="muted">Le paiement par PayPal n’est pas encore configuré.</p>';
}
function founderPanel(p){
 const f=p.founder||{};
 const styles=Object.fromEntries(Object.entries(packStyles).filter(([id])=>!["winter","halloween","spring"].includes(id)||f.events?.[id]));
 if(!packActive()){
  const expired=!!f.expires_at&&f.expires_at<=Date.now()/1000,key=renewalKey(p);
  const declined=expired&&renewalOpened!==key&&renewalWasDeclined(key);
  const prompt=expired&&renewalOpened!==key&&!declined;
  return `<section class="panel form"><h2>Pack Fondateur</h2>
  <p class="sub">${expired?"Ton pack a expiré.":"Titres, cadres, GIF, cartes et habillages de clips."}</p>
  ${prompt?`<p>Tu souhaites renouveler ton abonnement ?</p><div class="row">${button("Oui, renouveler","pack-renew","primary")}${button("Non, plus tard","pack-decline","subtle")}</div>`
   :declined?button("Voir les durées","pack-renew","subtle"):packPayments()}</section>`;
 }
 const expiry=f.expires_at
  ?`<p class="sub">${esc(paidPackPlans[f.plan]||"")} · Expire le ${esc(clock(f.expires_at))} · <strong id="pack-countdown">${esc(packTime(f.expires_at))}</strong></p><details><summary>Renouveler mon pack</summary>${packPayments()}</details>`
  :`<p class="sub">${f.plan==="lifetime"?"Accès à vie":"Accès existant · Sans échéance définie"}</p>`;
 return `<section class="panel form"><h2>Carte de fondateur ${esc(packNumber(f))}</h2><p class="sub">Membre depuis le ${esc(new Date(f.since*1000).toLocaleDateString("fr-FR"))} · ${esc(packTitles[f.title]||"")}</p>
 ${expiry}
 <form id="founder-style" class="form"><label>Titre exclusif<select name="title">${packOpts(packTitles,f.title)}</select></label>
 <label>Cadre d’avatar<select name="avatar">${packOpts(styles,f.avatar)}</select></label>
 <label>Cadre de bannière<select name="banner">${packOpts(styles,f.banner)}</select></label>
 <label>Thème personnel de l’application<select name="text">${packOpts(styles,f.page)}</select></label>
 <p class="muted">Le thème personnalise tout Studio. Les événements du staff restent visibles.</p>
 <label>Style d’ouverture et de clips<select name="kind">${packOpts(styles,f.intro)}</select></label>
 <div><button class="button primary">Enregistrer mon style</button></div></form>
 ${["winter","halloween","spring"].includes(state.theme)&&!f.events?.[state.theme]?`<div>${button(`Récupérer le style ${packStyles[state.theme]}`,"pack-event","primary")}</div>`:""}
 <div class="row">${button("Exporter ma carte joueur","pack-card")}${state.season_start?button("Exporter mon récap de saison","pack-season"):""}
 ${lastCardPath?button("Ouvrir le dossier des cartes","pack-open-cards"):""}</div>
 ${lastCardPath?`<p class="muted" role="status">Carte enregistrée · ${esc(lastCardPath)}</p>`:""}
 <div><h3>Vitrine de clips</h3>${list(f.clips).map(name=>`<div class="row">${packButton("Lire","clip-open",name)}${packButton("Retirer","pack-pin",name)} <span class="muted">${esc(name)}</span></div>`).join("")||'<p class="muted">Épingle jusqu’à trois clips depuis le Studio de clips.</p>'}</div>
 </section>`;
}
async function founderCard(kind,id){
 if(!packActive())return;
 const p=state.profile,f=p.founder;
 let title="Carte joueur", subtitle=`${packTitles[f.title]||"Fondateur"} · ${packNumber(f)}`, lines=[];
 if(kind==="pack-match"){
  const match=histories().find(m=>m.id===id);
  if(!match)throw Error("Match introuvable.");
  title=match.mode;subtitle=`${match.won?"Victoire":"Défaite"} · ${clock(match.at)}`;
  lines=[[list(match.final_score).length===2?"Score final":"Score individuel",list(match.final_score).length===2?match.final_score.join(" – "):match.score],["Buts",match.goals],["Tirs",match.shots],["Arrêts",match.saves],["Passes",match.assists]];
 }else if(kind==="pack-season"){
  const recap=state.season_recap||{},since=number(state.season_start),history=list(state.history).filter(m=>m.at>=since);
  if(!since)throw Error("La date de début de saison n’est pas configurée.");
  title="Récap de saison";subtitle=`Depuis le ${new Date(since*1000).toLocaleDateString("fr-FR")}`;
  lines=[["Matchs de ligue",recap.played],["Victoires de ligue",recap.wins],["Meilleur rang enregistré",recap.best_elo?`${tiers.find(([n])=>recap.best_elo>=n)?.[1]||"—"} · ${recap.best_elo} Elo`:"—"],["Meilleur score individuel",Math.max(0,...history.map(m=>number(m.score)))],["Buts enregistrés",summ(history,"goals")]];
 }else{
  const mostPlayed=list(state.modes).slice().sort((a,b)=>number(p.ratings?.[b.id]?.played)-number(p.ratings?.[a.id]?.played))[0];
  const r=p.ratings?.[mostPlayed?.id];
  lines=[["Mode le plus joué en ligue",r?.played?mostPlayed.name:"—"],["Rang Rocket Ladder",r?.played?(tiers.find(([n])=>r.elo>=n)?.[1]||"—"):"Non classé"],["Elo Rocket Ladder",r?.elo??"—"]];
 }
 const canvas=document.createElement("canvas");canvas.width=1200;canvas.height=675;
 const ctx=canvas.getContext("2d"), color=({moon:"#b4a2ff",cyan:"#61ecff",chrome:"#ff9dd5",gold:"#ffe278",winter:"#b3ecff",halloween:"#ffab69",spring:"#a7f4bf"})[f.banner||f.intro]||"#61ecff";
 const grad=ctx.createLinearGradient(0,0,1200,675);grad.addColorStop(0,"#17192e");grad.addColorStop(1,"#070b15");
 ctx.fillStyle=grad;ctx.fillRect(0,0,1200,675);ctx.fillStyle=color;ctx.fillRect(0,0,15,675);
 const text=(value,x,y,size,fill="#f3f6ff")=>{ctx.font=`700 ${size}px Segoe UI`;ctx.fillStyle=fill;ctx.fillText(String(value??"—"),x,y,1065-x);};
 text("ROCKET LADDER   /   FONDATEUR",55,65,21,color);text(title,55,144,61);
 text(p.name,55,214,44);text(subtitle,55,260,25,color);
 for(const [i,[label,value]] of lines.entries()){text(label,55,332+i*53,25,"#b6c4df");text(value,620,332+i*53,29);}
 const encoded=canvas.toDataURL("image/png");
 if(!encoded.startsWith("data:image/png;base64,"))throw Error("La carte n’a pas pu être convertie en PNG.");
 lastCardPath=await window.ladderSaveFounderCard(encoded.slice("data:image/png;base64,".length));
 if(page==="profile")profile();
 notify(`Carte enregistrée · ${lastCardPath}`);
}
function profile(){
 const p=state.profile,g=p.game||{},needsAccount=!g.id;
 const notices=list(p.staff_notices).slice(-8).reverse();
 const avatar=profileImage(!packActive()&&p.avatar?.startsWith("data:image/gif;")?"":p.avatar);
 const banner=profileImage(!packActive()&&p.banner?.startsWith("data:image/gif;")?"":p.banner);
 const f=packActive()?p.founder:{};
 const title=titleBadge(p.title)+customTitleBadge(p.custom_title), premiumTitle=f.title==="pioneer"?packTitles.pioneer:"";
 view.innerHTML=`<div class="pack-profile-page">
 <section class="profile-hero pack-banner" data-pack-style="${esc(f.banner||"")}">${banner?`<img class="profile-banner" src="${banner}" alt="">`:""}
 <div class="pack-banner-corners" aria-hidden="true">${["tl","tr","bl","br"].map(pos=>decorMark(f.banner,`pack-banner-motif pos-${pos}`)).join("")}</div>
 <div class="profile-front"><div class="pack-avatar-holder" data-pack-style="${esc(f.avatar||"")}">
 ${avatar?`<img class="profile-avatar" src="${avatar}" alt="">`:`<div class="profile-avatar initial">${esc(p.name.slice(0,1).toUpperCase())}</div>`}
 ${decorMark(f.avatar,"pack-avatar-motif")}</div>
 <div><div class="row"><h1>${esc(p.name)}</h1>${staffBadges(p.staff_badges)}${packBadge(packActive())}</div>
 <p class="sub">ID Rocket Ladder <code>${esc(p.id)}</code></p>
 <p class="sub">${needsAccount?"Associe un compte pour débloquer tes statistiques.":"Profil Rocket Ladder · "+esc(g.handle)}</p>
 ${title||premiumTitle?`<div class="profile-titles"><span class="profile-titles-label">Titre</span>${title}${premiumTitle?`<span class="staff-title pack-title">${esc(premiumTitle)}</span>`:""}</div>`:""}</div></div></section>
 <div class="grid two section"><div class="form">
 ${founderPanel(p)}
 ${notices.length?`<section class="panel form"><h2>Notifications de modération</h2>
 ${p.mute_until>Date.now()/1000?`<p class="warn">Muet jusqu’au ${esc(clock(p.mute_until))}</p>`:""}
 ${notices.map(n=>`<div><strong>${esc(sanctions[n.kind])}</strong> · <small>${esc(clock(n.at))}</small><p class="sub">${esc(n.reason)}</p></div>`).join("")}</section>`:""}
 <form id="profile" class="panel form"><h2>Profil public</h2>
 <label>Pseudo<input name="name" minlength="2" maxlength="24" value="${esc(p.name)}" required></label>
 <label class="check"><input type="checkbox" name="live" ${p.live?"checked":""}>Partager mes performances en cours</label>
 <div><button class="button primary">Enregistrer</button></div></form>
 <section class="panel form"><h2>Photo et bannière</h2>
 <label>Photo de profil<input type="file" id="avatar-file" accept="image/png,image/jpeg,image/webp${packActive()?",image/gif,.gif":""}"></label>
 <label>Bannière<input type="file" id="banner-file" accept="image/png,image/jpeg,image/webp${packActive()?",image/gif,.gif":""}"></label>
 ${packActive()?'<p class="muted">GIF premium · avatar jusqu’à 2 Mo et 1024 × 1024 · bannière jusqu’à 4 Mo et 2560 × 1440.</p>':""}
 <div class="row">${avatar?button("Retirer la photo","clear-avatar"):""}${banner?button("Retirer la bannière","clear-banner"):""}</div></section>
 <section class="panel form"><h2>Session</h2>${button("Déconnecter mon compte","logout")}
 ${p.role==="owner"?'<p class="sub">Accès Direction actif.</p>':supportRole()?`<p class="sub">${esc(roles[p.role])}</p>`:""}
 <div id="direction-tools" hidden></div></section>
 </div><div class="form">
 <section class="panel form"><h2>Comptes de jeu</h2>
 ${list(p.accounts).map(a=>{const key=accountKey(a),played=list(state.history).filter(m=>m.account===key);return `<div class="account-row row spread"><div><strong>${esc(a.handle)}</strong>
 <p class="sub">${esc(platforms[a.platform])} · ${accountKey(a)===accountKey(g)?"Actif":"Enregistré"}</p>
 <p class="muted">${played.length} partie(s) · ${played.filter(m=>m.won).length} victoire(s)</p></div><div class="row">
 ${accountKey(a)!==accountKey(g)?`<button class="button" data-action="activate-account" data-id="${esc(accountKey(a))}">Activer</button>`:""}
 <button class="button subtle" data-action="account-history" data-id="${esc(key)}">Historique</button>
 <button class="button subtle" data-action="remove-account" data-id="${esc(accountKey(a))}">Retirer</button></div></div>`;}).join("")}
 <div class="local-epic form">
 <h3>Détection automatique</h3>
 <p class="muted">Lance Rocket League. Active la détection une première fois et redémarre le jeu. Pour reconnaître ton compte, rejoins une équipe seul dans un match hors ligne ou dans un match privé en ligne sans bots. Dans un match privé, vérifie le pseudo avant de confirmer.</p>
 <div>${button("Activer la détection du jeu","enable-local")}</div>
 <p id="game-detection-status" class="muted" aria-live="polite">${esc(detectionText())}</p>
 <div id="game-detection-preview"></div>
 <p id="local-epic-status" class="muted" aria-live="polite"></p></div></section>
 <section class="panel"><h2>Mes ligues Rocket Ladder</h2>
 ${table(["Mode","Rang","Elo"],state.modes.map(m=>{const r=p.ratings?.[m.id];return [m.name,r,r?.elo??1000];}),{1:r=>rankBadge(r?.elo,r?.played)})}</section></div></div></div>`;
}
async function uploadMedia(file,kind){
 if(!file||file.size>30*1024*1024){notify("Choisis une image de moins de 30 Mo.");return;}
 try{
  if(file.type==="image/gif"||/\.gif$/i.test(file.name)){
   if(!packActive()){notify("Les GIF sont réservés au Pack Fondateur actif.");return;}
   const limit=kind==="avatar"?2:4;
   if(file.size>limit*1024*1024){notify(`Choisis un GIF de ${limit} Mo maximum.`);return;}
   const encoded=await new Promise((resolve,reject)=>{
    const reader=new FileReader();
    reader.onload=()=>resolve(String(reader.result).replace(/^data:[^,]+,/,"data:image/gif;base64,"));
    reader.onerror=()=>reject(reader.error);
    reader.readAsDataURL(file);
   });
   await doAction({action:"profile-media",kind,[kind]:encoded});
   return;
  }
  const bitmap=await createImageBitmap(file),size=kind==="avatar"?[256,256]:[1180,340];
  const canvas=document.createElement("canvas");canvas.width=size[0];canvas.height=size[1];
  const ctx=canvas.getContext("2d");const zoom=Math.max(size[0]/bitmap.width,size[1]/bitmap.height);
  ctx.drawImage(bitmap,(size[0]-bitmap.width*zoom)/2,(size[1]-bitmap.height*zoom)/2,bitmap.width*zoom,bitmap.height*zoom);
  bitmap.close();
  let q=.88,encoded=canvas.toDataURL("image/jpeg",q),limit=kind==="avatar"?80000:240000;
  while(encoded.length>limit&&q>.32){q-=.1;encoded=canvas.toDataURL("image/jpeg",q);}
  await doAction({action:"profile-media",kind,[kind]:encoded});
 }catch(e){notify("Impossible de préparer cette image.");}
}
document.addEventListener("keydown",event=>{
 if(event.repeat||!event.ctrlKey||!event.shiftKey||!event.altKey||event.code!=="KeyD"||page!=="profile")return;
 const profile=state?.profile, panel=$("direction-tools");
 if(!panel||!(profile?.role==="owner"||profile?.can_claim_direction))return;
 event.preventDefault();
 panel.hidden=!panel.hidden;
 panel.innerHTML=panel.hidden?"":profile.role==="owner"
  ?`<form class="form section" id="staff-access-key"><h3>Activation par clé</h3>
   <label>Identifiant Rocket Ladder<input name="user" maxlength="80" spellcheck="false" required></label>
   <label>Clé de l’hébergeur<input name="key" type="password" autocomplete="off" required></label>
   <button class="button">Activer l’accès staff</button></form>`
  :`<form class="form section" id="claim-owner"><h3>Activation Direction</h3>
   <label>Clé fondateur<input name="key" type="password" autocomplete="off"></label>
   <button class="button">Activer la Direction</button></form>`;
 if(!panel.hidden)panel.querySelector("input")?.focus();
});
function canResetPlayer(user){return packManager()&&lowerRole(user);}
function staffAccountTools(user){
 if(!lowerRole(user))return "";
 const dates=[user.ban_until?user.ban_until===-1?"Banni définitivement":user.ban_until>Date.now()/1000?`Banni jusqu’au ${clock(user.ban_until)}`:"":"",user.mute_until>Date.now()/1000?`Muet jusqu’au ${clock(user.mute_until)}`:""].filter(Boolean);
 const notices=list(user.notices).slice(-5).reverse();
 return `<details class="staff-tools"><summary>Sanctions et historique</summary>
 ${dates.length?`<p class="warn">${esc(dates.join(" · "))}</p>`:""}
 <form class="staff-sanction form" data-id="${esc(user.id)}">
 <div class="row"><label>Action<select name="kind">${packOpts(sanctions,"warning")}</select></label>
 <label>Durée en minutes<input name="minutes" type="number" min="0" max="525600" value="60" required></label></div>
 <label>Motif<input name="text" maxlength="300" required></label>
 <small class="muted">0 minute correspond à un bannissement permanent.</small>
 <div><button class="button">Appliquer</button></div></form>
 ${notices.map(n=>`<p class="sub"><strong>${esc(sanctions[n.kind])}</strong> · ${esc(clock(n.at))} · ${esc(n.reason)}</p>`).join("")}
 </details>${packManager()?`<details class="staff-tools"><summary>Gérer le profil et le rôle</summary>
 <form class="staff-role row" data-id="${esc(user.id)}"><label>Rôle<select name="kind">
 ${Object.entries(roles).filter(([role])=>roleRank[role]<roleRank[state.profile.role]).map(([role,label])=>opt(role,label,user.role===role)).join("")}
 </select></label><button class="button">Enregistrer le rôle</button></form>
 <form class="staff-profile row" data-id="${esc(user.id)}"><label>Nouveau pseudo<input name="name" value="${esc(user.name)}" minlength="2" maxlength="24" required></label>
 <button class="button">Renommer</button></form>
 <div class="row">${socialButton("Retirer l’avatar","staff-clear-avatar",user)}${socialButton("Retirer la bannière","staff-clear-banner",user)}</div>
 </details>`:""}`;
}
function ownerNames(){
 const box=$("owner-results");
 if(!box)return;
 box.innerHTML=ownerMatches.length?ownerMatches.map(user=>`<div class="form section"><div class="row"><strong>${esc(user.name)}</strong> ${staffBadges(user.staff_badges)} ${titleBadge(user.title)} ${customTitleBadge(user.custom_title)} ${packBadge(user.founder)}
 ${packManager()&&user.founder?packButton("Retirer le pack","pack-revoke",user.id):""}
 </div>
 <p class="sub">${esc(roles[user.role]||"Joueur")} · ID <code>${esc(user.id)}</code></p>
 ${staffAccountTools(user)}
 ${packManager()?`<form class="pack-grant row" data-id="${esc(user.id)}">
 <p class="sub">Pack actuel · ${esc(packStatus(user.pack_plan,user.pack_expires_at,user.founder))}</p>
 <label>Durée<select name="plan">${packOpts(allPackPlans,packDrafts.get(user.id)||user.pack_plan||"1m")}</select></label>
 <button class="button" type="submit" value="set">${user.founder?"Appliquer la durée":"Activer le pack"}</button>
 ${user.founder&&user.pack_plan!=="lifetime"?'<button class="button subtle" type="submit" value="grant">Prolonger</button>':""}</form>`:""}
 ${canResetPlayer(user)?socialButton("Créer un code de réinitialisation","staff-reset",user):""}
 ${staffResetResult?.id===user.id&&staffResetResult.issuer===state.profile.id?`<label>Code privé · expire après 15 minutes<input readonly value="${esc(staffResetResult.code)}"></label><p class="muted">Remets le code et son identifiant au joueur après avoir vérifié son identité.</p>`:""}
 ${packManager()&&lowerRole(user)?`<form class="title-form row" data-id="${esc(user.id)}">
 <select name="title" aria-label="Titre de ${esc(user.name)}" class="compact-select">
 ${opt("","Aucun titre",!user.title)}${Object.entries(titles).map(([id,label])=>opt(id,label,user.title===id)).join("")}
 </select><button class="button primary">Attribuer le titre</button></form>
 <form class="custom-title-form row" data-id="${esc(user.id)}">
 <label>Titre personnalisé<input name="title" maxlength="40" value="${esc(user.custom_title||"")}" placeholder="Vide pour le retirer"></label>
 <button class="button">Enregistrer le titre</button></form>
 <form class="staff-badge row" data-id="${esc(user.id)}">
 <label>Badge staff<select name="kind" class="compact-select">
 ${opt("","Aucun badge",!user.staff_badge)}
 ${Object.entries(staffLabels).filter(([id])=>state.profile.role==="owner"||!["direction","administrator"].includes(id)).map(([id,label])=>opt(id,label,user.staff_badge===id)).join("")}
 </select></label><button class="button">Enregistrer le badge</button></form>`:""}</div>`).join(""):'<p class="muted">Recherche un pseudo ou un identifiant pour afficher les comptes.</p>';
}
async function ownerSearch(){
 try{ownerMatches=await window.ladderOwnerPlayers(ownerQuery);ownerNames();}
 catch(e){notify(e);}
}
function staff(){
 view.innerHTML=`${heading("Modération","Gère les comptes, les sanctions et les litiges.")}
 ${packManager()?`<form id="staff-theme" class="panel form section"><h2>Thème événementiel</h2>
 <div class="row"><label>Thème de la communauté <select name="kind">${Object.entries(themes).map(([v,n])=>opt(v,n,(state.theme||"normal")===v)).join("")}</select></label>
 <button class="button primary">Appliquer</button></div></form>`:""}
 <section class="panel form section"><h2>Gestion des comptes</h2>
 <form id="owner-search" class="row"><input name="query" placeholder="Pseudo ou identifiant Rocket Ladder" value="${esc(ownerQuery)}" maxlength="70">
 <button class="button">Rechercher</button></form><div id="owner-results"></div></section>
 <div class="form section">${list(state.disputes).length?list(state.disputes).map(m=>`
 <form class="panel form staff-score" data-id="${esc(m.id)}"><h2>${esc(modeName(m.mode))} · ${esc(m.id)}</h2>
 <p class="sub">Déclarations ${esc(JSON.stringify(m.reports))}</p><div class="row"><label>Bleus<input name="blue" type="number" min="0" max="99" required></label>
 <label>Oranges<input name="orange" type="number" min="0" max="99" required></label><button class="button primary">Valider</button>
 <button type="button" class="button" data-action="cancel" data-id="${esc(m.id)}">Annuler le match</button></div></form>`).join("")
 :'<section class="panel">Aucun litige en cours.</section>'}</div>`;
 ownerNames();
}
function render(){
 paintRenewalBanner();
 document.body.classList.toggle("signed-out",!state);
 sessionHeader();
 if(!state){
  if(game.signed){
   view.innerHTML=`<section class="auth-card form" aria-label="Session Rocket Ladder"><h2>Session enregistrée</h2>
   <p>Rocket Ladder attend une réponse du serveur pour ouvrir ton compte.</p>
   <div class="row">${button("Réessayer","restore-session","primary")}${button("Déconnecter mon compte","logout","subtle")}</div></section>`;
  }else login();
  return;
 }
 if(!state.profile.game?.id && !["overview","profile","friends","publicProfile","support","community","clips"].includes(page) && !(page==="staff" && modRole())){page="profile";}
 document.querySelectorAll("nav button").forEach(button=>button.classList.toggle("selected",button.dataset.page===page));
 ({overview,history,performance:statistics,live,league,community,friends,support:supportPage,clips,profile,staff,publicProfile}[page]||overview)();
 if(page==="profile")updateDetection();
}
async function refresh(force=false,report=true){
 if(loading){
  if(!force)return loading;
  await loading;
  if(loading)return refresh(force,report);
 }
 loading=(async()=>{
  try{
   const prev=state;state=await window.ladderState();
   const oldPack=prev?.profile.founder,newPack=state.profile.founder;
   const changedPack=oldPack?.active!==newPack?.active||oldPack?.expires_at!==newPack?.expires_at;
   if(oldPack?.active&&!newPack?.active&&newPack?.expires_at<=Date.now()/1000&&lastExpiryNotice!==renewalKey(state.profile)){
    lastExpiryNotice=renewalKey(state.profile);
    notify("Ton Pack Fondateur a expiré. Ouvre ton profil pour choisir si tu souhaites le renouveler.");
   }
   const latestNotice=list(state.profile.staff_notices).at(-1);
   const previousNotice=list(prev?.profile.staff_notices).at(-1);
   if(prev&&latestNotice&&JSON.stringify(latestNotice)!==JSON.stringify(previousNotice)){
    notify(`${sanctions[latestNotice.kind]} · ${latestNotice.reason}`);
   }
   const changedRole=prev?.profile.role!==state.profile.role;
   if(changedRole&&page==="staff"&&!modRole())page="support";
   const changedAccount=accountKey(prev?.profile.game)!==accountKey(state.profile.game);
   if(changedAccount)accountFilter="";
   if(force||!prev||changedRole||(changedPack&&["profile","clips","history"].includes(page))||(changedAccount&&["overview","profile","history","performance"].includes(page))){render();}
   else if(JSON.stringify(prev)!==JSON.stringify(state)){
    if(page==="community"){updateChat();}
    else if(!document.activeElement?.matches("input,textarea,select")&&["overview","league","history","performance","staff"].includes(page)){render();}
   }
  }catch(e){
   if(game.signed||state){
    try{
     game=await window.ladderStatus();
     if(!game.signed){state=null;page="overview";registration=false;}
     if(!state)render();
    }catch{}
   }
   if(report)notify(e);
  }
 })();
 try{await loading;}finally{loading=null;}
}

async function switchGameAccount(key,control){
 if(switchingAccount||key===accountKey(state?.profile.game))return;
 switchingAccount=true;
 control.disabled=true;
 try{
  await window.ladderAction({action:"switch-account",id:key});
  accountFilter="";
  await refresh(true);
 }catch(e){notify(e);}
 finally{
  switchingAccount=false;
  if(state&&["profile","performance"].includes(page))render();
 }
}
async function doAction(payload){
 try{await window.ladderAction(payload);notify("Enregistré.");await refresh(true);}catch(e){notify(e);}
}
let manualUpdateCheck=false;
async function showUpdate(){
 const info=await window.ladderUpdateState();
 const banner=$("update-banner"),install=$("update-install");
 banner.hidden=!(info.version||manualUpdateCheck);
 install.hidden=!info.version;
 install.disabled=info.working;
 $("update-message").textContent=info.message||(info.working?"Recherche d’une mise à jour…":info.version?`Mise à jour ${info.version} disponible`:`Rocket Ladder ${info.installed} est à jour.`);
}
$("update-check").addEventListener("click",async()=>{
 $("header-menu").open=false;
 manualUpdateCheck=true;
 try{await window.ladderUpdateCheck();await showUpdate();}catch(e){notify(e);}
});
$("update-install").addEventListener("click",async()=>{
 $("update-install").disabled=true;
 try{await window.ladderUpdateInstall();await showUpdate();}catch(e){notify(e);await showUpdate();}
});
$("header-profile").addEventListener("click",()=>{
 const details=$("header-menu");
 details.open=false;
 if(state){page="profile";render();}
});
document.querySelector("nav").addEventListener("click",event=>{
 const target=event.target.closest("[data-page]");if(!target)return;
 choosingClipKey=false;
 page=target.dataset.page;
 if(state&&!state.profile.game?.id&&!["overview","profile","friends","publicProfile","support","community","clips"].includes(page)&&!(page==="staff"&&modRole())){notify("Associe d’abord ton compte de jeu dans Profil.");page="profile";}
 render();if(page==="clips")loadClips();
});
$("quit").addEventListener("click",()=>window.ladderQuit());
view.addEventListener("submit",async event=>{
 event.preventDefault();const form=event.target, data=Object.fromEntries(new FormData(form));
 switch(form.id){
 case "reset-confirm":{
  if(busy)return;
  if(data.password!==data.repeat){oauthNotice("Les deux mots de passe doivent être identiques.",true);break;}
  authLock(true);
  try{
   await window.ladderPasswordRecovery({id:data.id,code:data.code,password:data.password});
   recoveryStage=false;
   registration=false;
   render();
   oauthNotice("Mot de passe modifié. Tu peux te connecter.");
  }catch(e){oauthNotice(e,true);}finally{authLock(false);}
  break;
 }
 case "login":
  if(busy)return;
  saveAuthDraft();authLock(true);
  try{await window.ladderAuth({name:data.name,email:data.email,password:data.password,register:registration});game=await window.ladderStatus();notify("");await refresh(true);}
  catch(e){oauthNotice(e,true);}finally{authLock(false);}
  break;
 case "support-open":case "support-reply":{
  await submitSupport(form,{action:form.id,id:supportSelected,kind:data.kind,name:data.name,text:data.text});
  break;
 }
 case "founder-style":await doAction({...data,action:"founder-style"});break;
 case "social-search":socialQuery=String(data.query||"").trim();await reloadSocial();break;
 case "social-message":{
  const peer=socialPeer, submit=form.querySelector("button");
  if(!peer||submit.disabled)break;
  submit.disabled=true;
  stopTyping();
  try{await window.ladderAction({action:"direct-message",user:peer,text:data.text});if(peer===socialPeer)form.reset();await reloadSocial();}
  catch(e){notify(e);}finally{submit.disabled=false;}
  break;
 }
 case "profile":await doAction({...data,action:"profile",live:!!data.live});break;
 case "game-account":await doAction({...data,action:"link-account"});break;
 case "message":{const reply=replyTo;replyTo="";await doAction({action:"message",text:data.text,kind:lfg?"lfg":"chat",mode:selection,reply});break;}
 case "result":await doAction({action:"report",id:state.match.id,blue:number(data.blue),orange:number(data.orange)});break;
 case "staff-theme":await doAction({action:"staff-theme",kind:data.kind});break;
 case "staff-access-key":case "claim-owner":
  form.elements.key.value="";
  await doAction({action:form.id,user:String(data.user||"").trim(),key:data.key});
  break;
 case "owner-search":staffResetResult=null;ownerQuery=data.query;await ownerSearch();break;
 default:
   if(form.classList.contains("pack-grant")){
    const buttons=[...form.querySelectorAll("button")];
    if(buttons.some(b=>b.disabled))break;
    buttons.forEach(b=>b.disabled=true);
    const user=form.dataset.id, kind=event.submitter?.value==="grant"?"grant":"set";
    packDrafts.set(user,data.plan);
    try{
     await window.ladderAction({action:"founder-access",user,kind,plan:data.plan});
     packDrafts.delete(user);
     await ownerSearch();
     notify(`Pack enregistré · ${allPackPlans[data.plan]}.`);
    }catch(e){notify(e);}finally{buttons.forEach(b=>b.disabled=false);}
   }
   if(form.classList.contains("staff-sanction")){
    await doAction({action:"staff-sanction",user:form.dataset.id,kind:data.kind,minutes:number(data.minutes),text:data.text});await ownerSearch();
   }
   if(form.classList.contains("staff-role")){
    await doAction({action:"staff-access",user:form.dataset.id,kind:data.kind});await ownerSearch();
   }
   if(form.classList.contains("staff-profile")){
    await doAction({action:"staff-profile",user:form.dataset.id,kind:"rename",name:data.name});await ownerSearch();
   }
   if(form.classList.contains("staff-score"))await doAction({action:"resolve",id:form.dataset.id,blue:number(data.blue),orange:number(data.orange)});
   if(form.classList.contains("staff-badge")){await doAction({action:"staff-badge",user:form.dataset.id,kind:data.kind});await ownerSearch();}
   if(form.classList.contains("custom-title-form")){await doAction({action:"staff-custom-title",user:form.dataset.id,title:data.title});await ownerSearch();}
   if(form.classList.contains("title-form")){await doAction({action:"staff-title",user:form.dataset.id,title:data.title});await ownerSearch();}
 
 }
});
view.addEventListener("input",event=>{
 if(event.target.form?.id!=="social-message"||!socialPeer)return;
 if(!event.target.value.trim()){stopTyping();return;}
 if(typingPeer!==socialPeer)stopTyping();
 typingPeer=socialPeer;
 if(Date.now()-lastTyping>=2500){
  lastTyping=Date.now();
  window.ladderTyping(typingPeer,true).catch(()=>{});
 }
 clearTimeout(typingTimer);
 typingTimer=setTimeout(stopTyping,3500);
});
view.addEventListener("change",async event=>{
 if(event.target.name==="plan"&&event.target.form?.classList.contains("pack-grant")){
  packDrafts.set(event.target.form.dataset.id,event.target.value);
 }
 if(event.target.id==="social-share"){
  try{await window.ladderAction({action:"social-privacy",live:event.target.checked});await reloadSocial();}
  catch(e){notify(e);paintSocial();}
 }
 if(event.target.id==="mode"){selection=event.target.value;render();}
 if(event.target.id==="days"){range=number(event.target.value);render();}
 if(event.target.id==="career-account")switchGameAccount(event.target.value,event.target);
 if(event.target.id==="history-account"){accountFilter=event.target.value;render();}
 if(event.target.id==="avatar-file")uploadMedia(event.target.files[0],"avatar");
 if(event.target.id==="banner-file")uploadMedia(event.target.files[0],"banner");
});
view.addEventListener("input",event=>{if(event.target.id==="chat-search"){chatQuery=event.target.value;updateChat();}});
view.addEventListener("keydown",async event=>{
 if(page!=="clips"||!choosingClipKey||savingClipKey||event.repeat)return;
 event.preventDefault();
 if(event.key==="Escape"){choosingClipKey=false;clips();$("clip-key")?.focus();return;}
 const key=event.key.length===1?event.key.toUpperCase():event.key;
 if(event.ctrlKey||event.altKey||event.shiftKey||event.metaKey||!/^(?:[A-Z0-9]|F(?:[1-9]|1[0-2]))$/.test(key))return;
 savingClipKey=true;
 try{await window.ladderClipKey(key);clipState={...clipState,key};notify(`Touche ${key} enregistrée.`);}
 catch(e){notify(e);}
 finally{savingClipKey=false;choosingClipKey=false;if(page==="clips"){clips();$("clip-key")?.focus();}}
});
view.addEventListener("click",async event=>{
 const button=event.target.closest("[data-action]");if(!button)return;
 const action=button.dataset.action;
 switch(action){
 case "reset-open":
  saveAuthDraft();recoveryStage=true;render();break;
 case "reset-back":
  recoveryStage=false;registration=false;render();break;
 case "auth-signin":case "auth-register":
  saveAuthDraft();registration=action==="auth-register";render();break;
 case "enable-local":
  button.disabled=true;
  try{await window.ladderEnableStats();$("local-epic-status").textContent="Détection activée. Ferme complètement Rocket League et relance-le.";}
  catch(e){$("local-epic-status").textContent=errorText(e);}finally{button.disabled=false;}
  break;
 case "confirm-game":
  button.disabled=true;
  try{await window.ladderConfirmGameAccount(button.dataset.id);await refresh(true);}
  catch(e){notify(e);}finally{button.disabled=false;}
  break;
 case "stats-observed":case "stats-career":
  statsScope=action==="stats-career"?"career":"observed";render();break;
 case "pack-renew":
  renewalOpened=renewalKey(state.profile);renewalDismissed="";render();break;
 case "pack-decline":
  declineRenewal();render();break;
 case "pack-paypal":
  try{
   const url=state.pack_payments?.[button.dataset.id];
   if(!url||!await window.ladderOpen(url))notify("Impossible d’ouvrir le lien PayPal.");
  }catch(e){notify(e);}
  break;
 case "pack-revoke":
  button.disabled=true;
  try{await doAction({action:"founder-access",user:button.dataset.id,kind:"revoke"});await ownerSearch();}
  finally{button.disabled=false;}
  break;
 case "pack-open-cards":
  if(!await window.ladderOpenFounderCards())notify("Le dossier des cartes est indisponible.");
  break;
 case "pack-card":case "pack-season":case "pack-match":
  button.disabled=true;
  try{await founderCard(action,button.dataset.id);}catch(e){notify(e);}finally{button.disabled=false;}
  break;
 case "pack-event":await doAction({action:"founder-event"});break;
 case "pack-pin":await doAction({action:"founder-clip",id:button.dataset.id});break;
 case "pack-intro":case "pack-outro":
  button.disabled=true;
  try{await window.ladderStyleFounderClip(button.dataset.id,action==="pack-intro"?"intro":"outro");await loadClips(true);}
  catch(e){notify(e);}finally{button.disabled=false;}
  break;
 case "support-select":
  supportDeletePending="";
  supportSelected=button.dataset.id;supportThread=null;paintSupport();await loadSupport();break;
 case "support-filter":
  supportFilter=button.dataset.id;paintSupport();break;
 case "support-delete-prompt":case "support-delete-cancel":
  supportDeletePending=action==="support-delete-prompt"?supportSelected:"";paintSupport();break;
 case "support-delete":
  if(supportDeletePending===supportSelected)await submitSupport(button,{action,id:supportSelected});
  break;
 case "support-claim":case "support-close":case "support-reopen":
  await submitSupport(button,{action,id:supportSelected});break;
 case "staff-clear-avatar":case "staff-clear-banner":
  await doAction({action:"staff-profile",user:button.dataset.id,kind:action==="staff-clear-avatar"?"clear-avatar":"clear-banner"});
  await ownerSearch();break;
 case "staff-reset":{
  const user=ownerMatches.find(row=>row.id===button.dataset.id);
  if(!user||!canResetPlayer(user))break;
  const issuer=state.profile.id;
  button.disabled=true;
  try{
   const result=await window.ladderAction({action:"staff-password-reset",user:user.id});
   if(state?.profile.id===issuer&&page==="staff"){
    staffResetResult={id:user.id,issuer,code:result.code};
    ownerNames();
    $("owner-results")?.querySelector("input[readonly]")?.select();
   }
  }catch(e){notify(e);}finally{button.disabled=false;}
  break;
 }
 case "staff-access":case "pack-admin":{
  const user=ownerMatches.find(row=>row.id===button.dataset.id);
  if(!user)break;
  button.disabled=true;
  const endpoint=action==="pack-admin"?"appointment-admin":"staff-access";
  const revoke=user.role===(action==="pack-admin"?"admin":"staff");
  await doAction({action:endpoint,user:user.id,kind:revoke?"revoke":"grant"});
  await ownerSearch();break;
 }
 case "open-public-profile":await openPublicProfile(button.dataset.id);break;
 case "public-back":page=profileFrom;render();break;
 case "public-message":socialPeer=button.dataset.id;page="friends";render();break;
 case "public-request":case "public-accept":
  button.disabled=true;
  try{
   await window.ladderAction({action:action==="public-request"?"friend-request":"friend-accept",user:button.dataset.id});
   await openPublicProfile(button.dataset.id);
  }catch(e){notify(e);}finally{button.disabled=false;}
  break;
 case "friend-open":
  if(socialPeer!==button.dataset.id){
   stopTyping();
   $("social-typing").textContent="";
   socialPeer=button.dataset.id;
   $("social-message").reset();
   $("social-thread").innerHTML='<p class="muted">Chargement…</p>';
  }
  paintSocial();await reloadSocial();break;
 case "friend-request":case "friend-accept":case "friend-remove":case "friend-block":case "friend-unblock":
  button.disabled=true;
  try{await window.ladderAction({action,user:button.dataset.id});await reloadSocial();}
  catch(e){notify(e);}finally{button.disabled=false;}
  break;
 case "dashboard-mode":selection=button.dataset.mode;render();break;
 case "dashboard-queue":
  if(!state.profile.game?.id){page="profile";notify("Associe d’abord ton compte de jeu.");render();break;}
  page="league";
  if(!state.queue&&!state.match)await doAction({action:"queue",mode:selection});
  render();break;
 case "dashboard-profile":statsScope="career";page="performance";render();break;
 case "dashboard-history":page="history";render();break;
 case "career-setup":
  page="profile";render();break;
 case "choose-clip-key":
  if(!savingClipKey){choosingClipKey=!choosingClipKey;clips();$("clip-key")?.focus();}
  break;
 case "restore-session":
  button.disabled=true;
  try{await refresh(true);}finally{button.disabled=false;}
  break;
 case "check-server":
  try{await window.ladderCommunityCheck();game=await window.ladderStatus();syncCommunityForm();}
  catch(e){oauthNotice(e,true);}
  break;
 case "account-history":
  accountFilter=button.dataset.id;page="history";render();break;
 case "logout":packDrafts.clear();lastCardPath="";supportDeletePending="";supportSelected="";supportTickets=[];supportThread=null;supportFilter="open";stopTyping();inboxEpoch++;chatAvatars.clear();inboxState=null;readThread="";$("social-notice").hidden=true;staffResetResult=null;ownerMatches=[];ownerQuery="";await window.ladderLogout();game={...game,signed:false};socialGeneration++;profileRequest++;playerCard=null;socialData={};socialPeer="";socialQuery="";accountFilter="";state=null;page="overview";registration=false;paintInbox();render();break;
 case "stats-doc":window.ladderOpen("https://www.rocketleague.com/developer/stats-api?lang=fr");break;
 case "activate-account":await switchGameAccount(button.dataset.id,button);break;
 case "remove-account":await doAction({action:"remove-account",id:button.dataset.id});break;
 case "clear-avatar":await doAction({action:"profile-media",kind:"avatar",avatar:""});break;
 case "clear-banner":await doAction({action:"profile-media",kind:"banner",banner:""});break;
 case "chat":case "mates":lfg=action==="mates";replyTo="";render();break;
 case "reply-chat":replyTo=button.dataset.id;updateChat();$("message")?.elements.text.focus();break;
 case "clear-reply":replyTo="";updateChat();break;
 case "clip-save":
  try{button.disabled=true;await window.ladderClipSave();notify("Clip enregistré.");}
  catch(e){notify(e);}finally{await loadClips(true);}break;
 case "clip-folder":case "clip-open":
  if(!await window.ladderClipOpen(button.dataset.id||""))notify("Aucun clip ou dossier disponible.");
  break;
 case "queue":case "leave":await doAction({action,mode:button.dataset.mode});break;
 case "delete":await doAction({action:"delete-message",id:button.dataset.id});break;
 case "cancel":await doAction({action:"cancel",id:button.dataset.id});break;
 }
});
const startupDelay=ms=>new Promise(resolve=>setTimeout(resolve,ms));

function offerStartupUpdate(version){
 const status=$("startup-status"),actions=$("startup-actions");
 const install=$("startup-install"),later=$("startup-later");
 status.textContent=`Mise à jour ${version} disponible`;
 actions.hidden=false;
 return new Promise(resolve=>{
  let timer;
  later.onclick=()=>{
   clearInterval(timer);
   actions.hidden=true;
   install.onclick=later.onclick=null;
   resolve();
  };
  install.onclick=async()=>{
   install.disabled=later.disabled=true;
   status.textContent="Téléchargement de la mise à jour…";
   try{
    await window.ladderUpdateInstall();
    timer=setInterval(async()=>{
     try{
      const info=await window.ladderUpdateState();
      if(info.message)status.textContent=info.message;
      if(!info.working){
       clearInterval(timer);
       install.disabled=later.disabled=false;
      }
     }catch(e){
      clearInterval(timer);
      status.textContent=errorText(e);
      install.disabled=later.disabled=false;
     }
    },350);
   }catch(e){
    status.textContent=errorText(e);
    install.disabled=later.disabled=false;
   }
  };
 });
}

async function checkStartupUpdate(){
 const status=$("startup-status");
 status.textContent="Recherche de mises à jour…";
 try{
  const until=Date.now()+3200;
  let info;
  do{
   info=await window.ladderUpdateState();
   if(!info.working)break;
   await startupDelay(150);
  }while(Date.now()<until);
  if(!info.working&&info.version)await offerStartupUpdate(info.version);
 }catch{
  // The application can start even when the update service is unavailable.
 }
 status.textContent="Démarrage de l’application…";
}

async function startStudio(){
 const opening=Date.now();
 try{
  await checkStartupUpdate();
  try{
   game=await window.ladderStatus();
   if(game.signed){
    $("startup-status").textContent="Restauration de ta session…";
    registration=false;
    await refresh(true,false);
    if(packActive())$("startup").dataset.packStyle=state.profile.founder.intro||"";
   }
   render();
  }catch{
   state=null;
   render();
   oauthNotice("Le moteur de Rocket Ladder ne répond pas. Ferme l’application puis relance-la.",true);
  }
  await startupDelay(Math.max(0,600-(Date.now()-opening)));
 }finally{
  document.body.classList.remove("booting");
  $("startup").hidden=true;
  document.querySelector("aside").inert=false;
  document.querySelector("main").inert=false;
 }
 showUpdate().catch(()=>{});
}

const supportCategories={account:"Compte et profil",technical:"Problème technique",moderation:"Modération",other:"Autre demande"};
let supportSelected="",supportDeletePending="",supportFilter="open",supportTickets=[],supportThread=null,supportLoading=false,supportViewer="";
function supportPage(){
 const viewer=`${state.profile.id}:${state.profile.role}`;
 if(supportViewer!==viewer){
  supportViewer=viewer;supportSelected="";supportTickets=[];supportThread=null;supportFilter="open";
 }
 view.innerHTML=`${heading("Assistance","Échange en privé avec l’équipe Rocket Ladder.")}
 <div class="support-layout">
 <div class="form">
  <details class="panel support-new"><summary>Nouvelle demande</summary>
   <form id="support-open" class="form section">
    <label>Catégorie<select name="kind">${packOpts(supportCategories,"technical")}</select></label>
    <label>Sujet<input name="name" maxlength="80" required></label>
    <label>Message<textarea name="text" maxlength="1500" required placeholder="Décris ce qui s’est passé et comment le reproduire."></textarea></label>
    <button class="button primary">Envoyer la demande</button>
   </form>
  </details>
  <section class="panel form"><h2>${supportRole()?"File d’assistance":"Mes demandes"}</h2><div id="support-filters" class="row"></div><div id="support-list" class="support-list"></div></section>
 </div>
 <section class="panel form support-thread"><div id="support-detail"></div>
 <form id="support-reply" class="form" hidden><label>Ta réponse<textarea name="text" maxlength="1500" required></textarea></label><div><button class="button primary">Envoyer</button></div></form>
 </section></div>`;
 paintSupport();loadSupport();
}
function paintSupport(){
 const box=$("support-detail");
 if(!box||page!=="support")return;
 $("support-filters").innerHTML=Object.entries({open:"Ouvertes",closed:"Fermées",all:"Toutes"}).map(([id,label])=>
  `<button class="button ${id===supportFilter?"primary":"subtle"}" type="button" data-action="support-filter" data-id="${id}">${label}</button>`).join("");
 const visible=supportTickets.filter(t=>supportFilter==="all"||t.closed===(supportFilter==="closed"));
 $("support-list").innerHTML=visible.map(t=>`<button type="button" class="support-ticket" data-action="support-select" data-id="${esc(t.id)}" aria-pressed="${t.id===supportSelected}">
 <strong>${esc(t.subject)}</strong><small>${esc(supportCategories[t.category])} · ${esc(supportRole()?t.name:clock(t.updated))}</small></button>`).join("")||'<p class="muted">Aucune demande dans cette liste.</p>';
 const t=supportThread;
 const details=t?`<div class="row spread"><h2>${esc(t.subject)}</h2><span class="chip">${t.closed?"Fermée":t.assigned?"Prise en charge":"En attente"}</span></div>
 <p class="sub">${esc(supportCategories[t.category])} · #${esc(t.id)}${t.assigned_name?` · Suivie par ${esc(t.assigned_name)}`:""}</p>
 ${supportRole()?`<div class="row section">${t.closed?button("Rouvrir","support-reopen")+button("Supprimer","support-delete-prompt","subtle"):button("Prendre en charge","support-claim")+button("Fermer","support-close")}</div>`:""}
 ${supportRole()&&t.closed&&supportDeletePending===t.id?`<div class="form section"><p>Supprimer définitivement cette demande et ses messages ?</p><div class="row">${button("Confirmer la suppression","support-delete")}${button("Annuler","support-delete-cancel")}</div></div>`:""}
 <div class="support-messages section">${list(t.messages).map(m=>`<article><div class="row spread"><strong>${esc(m.name)} ${m.staff?'<span class="chip">Équipe</span>':""}</strong><small class="muted">${esc(clock(m.at))}</small></div><p>${esc(m.text)}</p></article>`).join("")}</div>`
 :`<h2>${supportSelected?"Chargement…":"Ouvre une demande"}</h2><p class="sub">Choisis une conversation dans la liste ou contacte l’équipe avec le formulaire.</p>`;
 if(box.dataset.snapshot!==details){box.dataset.snapshot=details;box.innerHTML=details;}
 $("support-reply").hidden=!t||t.closed;
}
async function loadSupport(){
 if(supportLoading||page!=="support"||!state)return;
 supportLoading=true;
 const user=state.profile.id, selected=supportSelected, viewer=supportViewer;
 try{
  const [tickets,thread]=await Promise.all([window.ladderSupport(""),selected?window.ladderSupport(selected):null]);
  if(state?.profile.id!==user||page!=="support"||viewer!==supportViewer||viewer!==`${state.profile.id}:${state.profile.role}`)return;
  supportTickets=list(tickets);
  if(selected===supportSelected)supportThread=thread;
  paintSupport();
 }catch(e){if(page==="support"&&selected===supportSelected)notify(e);}
 finally{
  supportLoading=false;
  if(state?.profile.id===user&&page==="support"&&selected!==supportSelected)loadSupport();
 }
}
async function submitSupport(control,payload){
 const submit=control.querySelector("button")||control;
 if(submit.disabled)return;
 submit.disabled=true;
 try{
  await window.ladderAction(payload);
  control.reset?.();
  if(payload.action==="support-delete"){
   supportSelected="";supportDeletePending="";supportThread=null;
   supportTickets=supportTickets.filter(ticket=>ticket.id!==payload.id);
   paintSupport();notify("Demande supprimée.");
  }
  if(payload.action==="support-open")notify("Demande envoyée à l’équipe.");
  await loadSupport();
 }catch(e){notify(e);}finally{submit.disabled=false;}
}


(async()=>{
 await startStudio();
 if(state){window.ladderPresence().catch(()=>{});loadInbox();}
 let publicRefresh=false;
 setInterval(async()=>{
  if(publicRefresh||page!=="publicProfile"||!playerCard||!state)return;
  publicRefresh=true;
  const previous=playerCard, request=profileRequest;
  try{
   const next=await window.ladderPublicProfile(previous.user.id);
   if(page==="publicProfile"&&request===profileRequest&&playerCard===previous&&JSON.stringify(next)!==JSON.stringify(previous)){
    playerCard=next;render();
   }
  }catch{}finally{publicRefresh=false;}
 },12000);
 setInterval(()=>{
  if(!state){inboxState=null;paintInbox();return;}
  if(page!=="friends"&&typingPeer)stopTyping();
  loadInbox();
  if(page==="friends")loadSocial();
  if(page==="support")loadSupport();
 },2000);
 setInterval(async()=>{
  try{await showUpdate();const before=game;game=await window.ladderStatus();sessionHeader();if(page==="live"&&state&&JSON.stringify(before.game)!==JSON.stringify(game.game))live();
   if(state)await refresh(false,false);
   else if(game.signed)await refresh(true,false);
   syncCommunityForm();
   updateDetection();
   if(page==="clips"&&state)await loadClips();

  }catch{}
 },3500);
})();

setInterval(()=>{
 paintRenewalBanner();
 const countdown=$("pack-countdown"), expires=state?.profile.founder?.expires_at;
 if(countdown&&expires){
  countdown.textContent=packTime(expires);
  if(!packActive())render();
 }
},1000);

setInterval(()=>window.ladderUpdateCheck().catch(()=>{}),30*60*1000);

setInterval(()=>{if(state)window.ladderPresence().catch(()=>{});},12000);
