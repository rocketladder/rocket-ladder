# Récupération du mot de passe

La récupération publique par e-mail est suspendue. La v1.0.19 du serveur et celle de l’application sont nécessaires pour utiliser les codes du staff.

1. Dans Modération → Gestion des comptes, rechercher le joueur par son pseudo ou son identifiant Rocket Ladder. Vérifier son identité et l’identifiant affiché avant de générer un code.
2. Cliquer sur Créer un code de réinitialisation. Transmettre en privé le code et l’identifiant au titulaire vérifié. Le code expire au bout de 15 minutes et ne fonctionne qu’une fois. Un nouveau code remplace le précédent.
3. Sur l’écran de connexion, le joueur clique sur J’ai un code du staff et choisit lui-même son nouveau mot de passe. La réinitialisation déconnecte les anciennes sessions après validation du code. Le joueur se connecte ensuite avec son adresse habituelle.

Le staff peut aider les joueurs. Les administrateurs peuvent également aider le staff. Le fondateur peut aider les administrateurs. Les badges d’affichage ne confèrent aucune permission.

L’identifiant Rocket Ladder est visible dans Profil et dans les résultats de recherche. Il est stable pour les comptes existants et utilisable dans Amis et Modération.

## Mise à jour Railway

Placer le contenu du projet directement à la racine du dépôt. Le Dockerfile est à côté de go.mod. Déployer ce commit sur le service Railway existant en conservant le volume /data et la configuration du domaine. Une fois le serveur actif, publier le nouveau .exe dans la release v1.0.19 et conserver Rocket-Ladder-Serveur.json parmi les fichiers de la release.
