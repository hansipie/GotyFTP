# GotyFTP - TODO & Feature Roadmap

Suivi de l'implémentation des fonctionnalités, hérité de RustyFTP et adapté au
portage Go.

**Légende :**
- ⭐ = Haute priorité
- 🎯 = Priorité moyenne
- 💡 = Nice to have
- ✅ = Complété

---

## ✅ Portage RustyFTP → Go

<details>
<summary>Cliquez pour voir les features portées</summary>

### 🎨 Visual & Formatting

#### ✅ 1. Coloration syntaxique
- [x] Prompt, messages de succès/erreur, listings
- **Package :** `internal/color` (remplace `owo-colors`)

#### ✅ 2. Prompt amélioré avec chemin courant
- [x] Format `ftp:/home/user>` avec truncation à 40 caractères

#### ✅ 3. Formatage amélioré des listings
- [x] Package `internal/listing` : tableau aligné, icônes, tri nom/taille/date
- [x] Options `-l`, `-S`, `-t`

### ⚡ Productivité

#### ✅ 4. Historique de commandes
- [x] Navigation ↑/↓, sauvegarde dans `~/.gotyftp/history`
- **Package :** `github.com/chzyer/readline`

#### ✅ 5. Auto-complétion
- [x] Complétion commandes, chemins distants et locaux
- [x] Fermeture automatique des guillemets ouverts

#### ✅ 6. Barres de progression
- [x] Pourcentage, vitesse, ETA pour tous les transferts
- [x] Échap pour annuler, Ctrl+B pour arrière-plan
- **Packages :** `internal/progress`, `internal/keys`

#### ✅ 7. Commandes par lots (mget, mput)
- [x] Support wildcards, option `-r` pour récursion (FTP uniquement)

### 🛠️ Fonctionnalités

#### ✅ 8. Commandes locales (lcd, lpwd, lls)

#### ✅ 10. Bookmarks / Connexions sauvegardées
- [x] `save-connection`, `connect`, `list-connections`, `remove-connection`
- **Package :** `github.com/BurntSushi/toml`

### 🎯 UX Details

#### ✅ 12. Messages contextuels et suggestions
- [x] "Did you mean 'ls'?" via Jaro-Winkler porté depuis `strsim`

#### ✅ 13. Confirmations pour actions dangereuses
- [x] Confirmation pour `delete`/`rmdir`, option `-f`

#### ✅ 14. Mode verbose
- [x] Flag `--verbose` et commande `verbose on/off`

#### ✅ 15. Aide contextuelle améliorée
- [x] `help <command>` avec exemples et aliases

### 🚀 Features Avancées

#### ✅ 16. Transfer resume
- [x] Reprise automatique avec Ctrl+B (`REST` pour FTP, seek pour SFTP)

#### ✅ 19. Transferts en arrière-plan pour SFTP
- [x] Parité complète avec FTP

### 🔧 Qualité de Code

#### ✅ 20. Tests
- [x] Tests unitaires portés depuis Rust (`pattern`, `listing`, `transfer`,
      `common`, `bookmarks`)
- [x] Tests du client FTP maison contre un serveur en mémoire
- [x] Tests end-to-end du binaire réel (FTP et SFTP)

#### ✅ 21. Gestion d'erreurs sûre
- [x] Sentinelles `ErrCancelled` / `ErrBackground` + `errors.Is`
- [x] Verrous encapsulés dans `transfer.Task` / `transfer.BatchTask`
      (`mutex_utils.rs` sans objet en Go)

#### ✅ 23. Documentation inline
- [x] Commentaires de package et doc comments sur tout l'API exporté

</details>

---

## 🔒 Sécurité

### ✅ 29. Validation des certificats et host keys ⭐
**Statut :** COMPLÉTÉ pendant le portage — voir
[docs/PORTING.md §4](docs/PORTING.md#4-deliberate-differences)

- [x] FTPS réellement chiffré (`AUTH TLS` + `PBSZ 0` + `PROT P`), certificats
      vérifiés (RustyFTP ouvrait une connexion en clair malgré `--secure`)
- [x] SFTP : vérification host key contre `~/.gotyftp/known_hosts` et
      `~/.ssh/known_hosts`, avec confirmation au premier contact
- [ ] Options CLI restantes : `--insecure`, `--cert <path>`, `--tls-version`

---

### 30. Sanitization des chemins utilisateur 🎯
**Priorité :** MOYENNE

- [ ] Créer `sanitizePath()` pour bloquer `../../../`
- [ ] Tester avec des chemins malicieux

---

### 38. Effacement complet des mots de passe 💡
**Priorité :** BASSE
**Problème :** les octets lus au terminal sont effacés, mais la copie `string`
passée aux clients de protocole est immuable (voir docs/PORTING.md §4.3)

- [ ] Faire circuler `[]byte` jusqu'aux appels d'authentification

---

## 🚧 Nouvelles Fonctionnalités

### 36. Ajouter support `-r` récursif à `mput` SFTP 🎯
**Priorité :** MOYENNE
**Note :** parité avec FTP pour les uploads récursifs

- [ ] Parser l'option `-r` dans `mput` SFTP
- [ ] Utiliser `common.CollectLocalFilesRecursive()`
- [ ] Créer les répertoires parents côté serveur (`client.MkdirAll`)

---

### 37. Ajouter commande `stat` à FTP 🎯
**Priorité :** MOYENNE
**Problème :** SFTP a `stat`, FTP non

- [ ] Utiliser `SIZE` + `MDTM` et parser `LIST` pour permissions/dates
- [ ] Afficher : Type, Taille, Date de modification

---

### 39. Corriger les défauts cosmétiques hérités 💡
**Priorité :** BASSE
**Note :** reproduits volontairement pour l'iso-fonctionnalité, listés dans
[docs/PORTING.md §5](docs/PORTING.md#5-faithfully-reproduced-quirks)

- [ ] Colonne STATUS de `jobs` alignée après coloration
- [ ] En-tête de `ls -l` aligné sur les lignes
- [ ] Barre de progression affichant "Uploading" lors des uploads
- [ ] `get &` sans nom de fichier doit afficher l'usage

---

## 🔧 Qualité de Code

### 33. Améliorer les messages d'erreur 🎯
**Priorité :** MOYENNE

- [ ] Suggestions contextuelles dans les erreurs réseau
- [ ] Distinguer "serveur injoignable" de "identifiants refusés"

---

### 34. CI/CD et automatisation 💡
**Priorité :** BASSE

- [ ] `.github/workflows/ci.yml` : build, `go vet`, `gofmt -l`, `go test -race`
- [ ] Matrice linux / macOS / windows
- [ ] `golangci-lint`

---

### 40. Couverture de tests des shells 🎯
**Priorité :** MOYENNE
**Note :** `internal/ftpcli` et `internal/sftpcli` ne sont couverts que par les
tests end-to-end

- [ ] Extraire le dispatch pour le tester sans connexion
- [ ] Mesurer avec `go test -cover ./...`

---

## 💡 Features Futures (Nice to Have)

### 9. Mode synchronisation
**Complexité :** Élevée

- [ ] `sync <local_dir> <remote_dir>` bidirectionnel
- [ ] Options `--upload`, `--download`, `--dry-run`

---

### 11. Logging
- [ ] Flag `--log-file <path>`
- [ ] Commande `log start/stop`
- **Package :** `log/slog` (stdlib)

---

### 17. Transferts parallèles
**Complexité :** Très élevée

- [ ] Pool de connexions
- [ ] Barres de progression multiples

---

### 41. Authentification SFTP par clé publique ⭐
**Priorité :** HAUTE
**Note :** absent de RustyFTP, mais standard pour SFTP

- [ ] Flag `--identity <path>`
- [ ] Support de `ssh-agent` via `SSH_AUTH_SOCK`
- [ ] Clés chiffrées avec passphrase

---

## 📦 Dépendances

```
github.com/chzyer/readline    prompt interactif, historique, complétion
github.com/pkg/sftp           client SFTP
golang.org/x/crypto           SSH
golang.org/x/term             saisie du mot de passe, détection TTY
golang.org/x/sys              modes terminal (Échap / Ctrl+B)
github.com/BurntSushi/toml    fichier de connexions
```

FTP, couleurs, barres de progression et correspondance floue sont implémentés
dans le dépôt plutôt qu'importés — voir
[docs/PORTING.md §2](docs/PORTING.md#2-dependency-mapping).

---

**Status global :** ✅ Portage iso-fonctionnel complet, + 2 correctifs de sécurité
**État compilation :** ✅ Build propre (linux / windows / darwin / bsd) | `go vet` clean | tests passants
