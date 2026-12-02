# Ligne de commande CorceLink

`corcelink` : le cloud public, les VPS, les réseaux privés et le reste du compte CorceLink, depuis un terminal ou un
script, par l'API v1. Une commande par route de l'API, générée depuis sa spécification OpenAPI.

```shell
corcelink login
corcelink cloud instances create --project-id prj-4c1e9a20 --name web-1 --type e1-2 --image debian-13 --ssh-key-ids sshk-12 --wait
corcelink cloud instances list
```

Documentation : page « La ligne de commande » de docs.corcelink.fr (`cloud-public/ligne-de-commande`).

## Comment c'est fait

| Dossier | Contenu |
| --- | --- |
| `openapi/` | copie de la spécification de l'API (`api/openapi/corcelink-api-v1.json` du panel) |
| `internal/gen/` | générateur : une commande par opération (groupe, ressources, verbe de l'operationId), arguments du chemin, options de la requête, des en-têtes et du corps, forme de la réponse, ce que `--wait` attend |
| `internal/spec/` | le modèle généré (`commandes.json`), embarqué dans le binaire |
| `internal/api/` | client HTTP : clé en en-tête, clé d'idempotence par écriture, nouvel essai sur 429 et 503, erreurs problem+json |
| `internal/cli/` | lecture de la ligne, aide (français, anglais), sorties (tableau, fiche, JSON, identifiants), attente, confirmation, profils, complétion |

Nouvelle version de l'API : copier la spécification dans `openapi/`, puis `go generate ./...` (le test `TestModeleAJour`
échoue tant que le modèle n'est pas régénéré). Un nom de commande bancal se corrige dans `overrides` du générateur.

## Construire et tester

```shell
go build -o corcelink .
go test ./...
```

Bout en bout, contre l'API du banc du panel :

```shell
php ../tests/terraform/serveur-api.php 8765 /tmp/cle &
CORCELINK_API_ENDPOINT=http://127.0.0.1:8765/v1 CORCELINK_API_KEY=$(cat /tmp/cle) go test -tags e2e -run TestBoutEnBout -v ./internal/cli/
curl -X POST http://127.0.0.1:8765/v1/_stop
```

`tests/cli-3550.php` le lance dans la suite du panel.

## Publier

1. Dépôt public GitHub `corcelink/corcelink-cli`, avec ce dossier à sa racine.
2. Clé GPG de signature des sommes : la partie privée et sa phrase de passe en secrets du dépôt, `GPG_PRIVATE_KEY` et `PASSPHRASE` (la même clé que le fournisseur Terraform convient).
3. Une étiquette `v0.1.0` poussée : `.github/workflows/release.yml` construit les archives (Linux, macOS, Windows ; x86-64 et ARM), les sommes `SHA256SUMS` et leur signature, et les publie sur la page des versions.
4. Passer la page de documentation `cloud-28-ligne-de-commande.md` à publiée (retirer `publie: non`).

## Licence

Copyright 2026 CorceLink. Sous licence Apache 2.0 : voir le fichier `LICENSE` (texte complet de la licence).
