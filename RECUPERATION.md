# Récupération du mot de passe

La récupération publique par e-mail est suspendue. La v1.0.19 du serveur et celle de l’application sont nécessaires pour utiliser les codes du staff.

1. Dans Modération → Gestion des comptes, rechercher le joueur par son pseudo ou son identifiant Rocket Ladder. Vérifier son identité et l’identifiant affiché avant de générer un code.
2. Cliquer sur Créer un code de réinitialisation. Transmettre en privé le code et l’identifiant au titulaire vérifié. Le code expire au bout de 15 minutes et ne fonctionne qu’une fois. Un nouveau code remplace le précédent.
3. Sur l’écran de connexion, le joueur clique sur J’ai un code du staff et choisit lui-même son nouveau mot de passe. La réinitialisation déconnecte les anciennes sessions après validation du code. Le joueur se connecte ensuite avec son adresse habituelle.

Le staff peut aider les joueurs. Les administrateurs peuvent également aider le staff. Le fondateur peut aider les administrateurs. Les badges d’affichage ne confèrent aucune permission.

L’identifiant Rocket Ladder est visible dans Profil et dans les résultats de recherche. Il est stable pour les comptes existants et utilisable dans Amis et Modération.

## Mise à jour Railway

Placer le contenu du projet directement à la racine du dépôt. Le Dockerfile est à côté de go.mod. Déployer ce commit sur le service Railway existant en conservant le volume /data et la configuration du domaine. Une fois le serveur actif, publier le nouveau .exe dans la release v1.0.19 et conserver Rocket-Ladder-Serveur.json parmi les fichiers de la release.

## Accès staff et Direction

La Direction correspond au compte titulaire du rôle interne owner. Dans Modération → Gestion des comptes, rechercher le membre par son ID puis ouvrir Gérer le profil et le rôle. Les badges restent des éléments d’affichage.

Dans Profil, Ctrl + Alt + Maj + D affiche ou masque le formulaire d’activation par clé. Pour la Direction existante, saisir l’identifiant du compte cible et la valeur de RL_STAFF_KEY si une activation par clé est nécessaire. Le formulaire ne récupère aucune valeur de clé auprès du serveur.

Pour l’installation du premier compte Direction sur Railway, configurer RL_DIRECTION_ACCOUNT_ID avec l’identifiant Rocket Ladder de ce compte et RL_OWNER_KEY avec sa clé d’activation. Une fois les variables déployées, le même raccourci affiche le formulaire fondateur sur ce compte désigné. Cette activation se ferme après la nomination de la Direction.

## Durées du Pack Fondateur

Dans Modération → Gestion des comptes, un administrateur ou la Direction choisit 1 mois, 3 mois, 1 an ou à vie. Attribuer une durée payante à un pack temporaire actif prolonge sa date actuelle. Le bouton Retirer le pack désactive immédiatement les avantages. Les anciens packs actifs sans date restent valides jusqu’à une modification par l’équipe.

Le joueur peut payer ou renouveler sur PayPal, puis l’équipe valide manuellement la durée. Configure les liens facultatifs RL_PAYPAL_1M_URL, RL_PAYPAL_3M_URL et RL_PAYPAL_1Y_URL dans Railway. RL_PAYPAL_URL sert de lien de secours pour les trois durées. Le pack à vie est attribué uniquement depuis le panneau staff et n’a pas de bouton de paiement.

Les animations GIF sont réservées au pack actif. À l’expiration ou au retrait, le profil réaffiche ses images fixes et les avantages sont masqués. Les personnalisations premium sont conservées pour une éventuelle réactivation.

## Équipe, assistance et modération

- Direction : tous les outils, y compris la nomination des administrateurs.
- Administrateur : sanctions et assistance, gestion des profils et des titres, réinitialisation des mots de passe et attribution des rôles Modérateur et Assistance Technique.
- Modérateur : bannir, rendre muet, avertir, supprimer les messages de la communauté et gérer les tickets.
- Assistance Technique : consulter et traiter les tickets.

Les titres et badges sont décoratifs. Les permissions viennent du rôle du compte. Les sanctions et changements de rôle s’appliquent aux comptes de rang inférieur. Une mise en sourdine bloque les publications et messages privés, tout en laissant l’accès à l’assistance. Un bannissement ferme les sessions et bloque la connexion jusqu’à sa levée ou son échéance.

L’onglet Assistance permet d’ouvrir un ticket privé. Le demandeur et l’équipe peuvent y répondre. L’équipe peut prendre en charge, fermer et rouvrir le ticket.

Les limites GIF de cette version remplacent les anciennes limites : 2 Mo et 1024 × 1024 pour l’avatar, 4 Mo et 2560 × 1440 pour la bannière. Le Pack Fondateur doit être actif.

## Durée du pack, capture et exports

Dans Modération → Gestion des comptes, Pack actuel affiche la durée enregistrée. Appliquer la durée fixe une nouvelle échéance à partir du jour de l’activation. Prolonger ajoute la période choisie au pack temporaire actif. L’accès à vie est sans échéance. Le joueur voit le temps restant dans son profil.

Avec FFmpeg 8.1 ou plus récent et le filtre gfxcapture, la capture démarre automatiquement dès qu’une fenêtre de Rocket League est détectée par l’application connectée. Le format est 720p / 30 FPS, ou 1080p / 60 FPS avec un Pack Fondateur actif. Le raccourci sauvegarde jusqu’aux 30 dernières secondes disponibles et joue une confirmation sonore après la création du clip. Le tampon a besoin d’au moins un segment avant le premier clip.

Les récapitulatifs de saison en PNG sont enregistrés dans Images → Rocket Ladder, avec un dossier Cartes de Rocket Ladder en secours. Le bouton Ouvrir le dossier des cartes apparaît après l’export.

La capture vidéo utilise Graphics Capture pour la fenêtre de Rocket League. Le son vient de la sortie audio Windows par défaut via WASAPI : utilise la même sortie pour Rocket League. Les autres sons joués sur cette sortie peuvent aussi être capturés. Utilise le mode fenêtré ou sans bordure. Les clips déjà enregistrés conservent leurs pistes d’origine.
