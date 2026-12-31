---
title: Installation
description: How to install Zirric on your system
---

# Installation

This guide covers available distribution packages. Zirric releases are still experimental, so expect alpha versions and occasional packaging changes.

::: callout warning Experimental packages
These packages may lag behind main and may change their version scheme.
:::

## Linux

Every [release](https://github.com/zirric-lang/zirric/releases) carries archives for Linux, macOS and Windows as well as `.deb`, `.apk` and Arch packages to install by hand. The package repositories below keep them up to date.

### Arch (btw)

Package index: https://code.knabel.dev/zirric-lang/-/packages/arch/zirric

1. Add the repository signing key:

```bash
wget -O sign.gpg https://code.knabel.dev/api/packages/zirric-lang/arch/repository.key
sudo pacman-key --add sign.gpg
sudo pacman-key --lsign-key 'zirric-lang@noreply.code.knabel.dev'
```

2. Add the repository to `/etc/pacman.conf`:

```toml
[zirric-lang.code.knabel.dev]
SigLevel = Required
Server = https://code.knabel.dev/api/packages/zirric-lang/arch/extras/$arch
```

3. Install:

```bash
sudo pacman -Sy zirric
```

For more details, see the Forgejo Arch registry documentation: https://forgejo.org/docs/latest/user/packages/arch/

### Alpine

Package index: https://code.knabel.dev/zirric-lang/-/packages/alpine/zirric

1. Add the registry URL to `/etc/apk/repositories`:

```
https://code.knabel.dev/api/packages/zirric-lang/alpine/$branch/$repository
```

2. Add the registry key:

```bash
sudo curl -JO https://code.knabel.dev/api/packages/zirric-lang/alpine/key
sudo mv key /etc/apk/keys/zirric-lang.rsa.pub
```

3. Install the package:

```bash
sudo apk add zirric
```

For more details, see the Forgejo Alpine registry documentation: https://forgejo.org/docs/latest/user/packages/alpine/

### Debian

Package index: https://code.knabel.dev/zirric-lang/-/packages/debian/zirric

1. Add the repository signing key and source:

```bash
sudo curl https://code.knabel.dev/api/packages/zirric-lang/debian/repository.key \
  -o /etc/apt/keyrings/forgejo-zirric-lang.asc

echo "deb [signed-by=/etc/apt/keyrings/forgejo-zirric-lang.asc] https://code.knabel.dev/api/packages/zirric-lang/debian $distribution $component" \
  | sudo tee -a /etc/apt/sources.list.d/forgejo.list
```

2. Update and install:

```bash
sudo apt update
sudo apt install zirric
```

For more details, see the Forgejo Debian registry documentation: https://forgejo.org/docs/latest/user/packages/debian/

### Linuxbrew

Install using [Homebrew on Linux](https://docs.brew.sh/Homebrew-on-Linux):

```bash
brew tap zirric-lang/tap
brew install zirric
```

## macOS

### Homebrew

Homebrew packages support Linux and macOS on Intel and ARM.

```bash
brew tap zirric-lang/tap
brew install zirric
```

## Cross-Platform

### asdf

Install the asdf plugin from [asdf-zirric](https://code.knabel.dev/zirric-lang/asdf-zirric.git):

```bash
asdf plugin add zirric https://code.knabel.dev/zirric-lang/asdf-zirric.git

# Show all installable versions
asdf list-all zirric

# Install specific version
asdf install zirric latest

# Set a version globally (on your ~/.tool-versions file)
asdf global zirric latest

# Now zirric commands are available
zirric --help
```

### Docker

Pull the latest container image:

```bash
docker pull ghcr.io/zirric-lang/zirric:latest
```

### Continuous integration

On a Forgejo or GitHub Actions runner, install Zirric with [`setup-action`](https://github.com/zirric-lang/setup-action):

```yaml
- name: Setup Zirric
  uses: https://github.com/zirric-lang/setup-action@v1 # Forgejo
  # uses: zirric-lang/setup-action@v1 # GitHub

- name: Install a specific version
  uses: https://github.com/zirric-lang/setup-action@v1
  with:
    zirric-version: "0.1.0"
```

GitHub resolves only `owner/repo` in `uses`; Forgejo takes the full URL. `zirric ci github` and `zirric ci forgejo` write a whole workflow using it — see [Continuous integration](/tooling/zirric-cli#continuous-integration).
