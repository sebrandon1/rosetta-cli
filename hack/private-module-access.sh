#!/usr/bin/env bash
# Configure git to fetch github.com/sebrandon1/rosetta over SSH using the
# read-only deploy key in $ROSETTA_DEPLOY_KEY. Used by CI only.
set -euo pipefail
: "${ROSETTA_DEPLOY_KEY:?ROSETTA_DEPLOY_KEY is not set}"
install -d -m 700 ~/.ssh
printf '%s\n' "$ROSETTA_DEPLOY_KEY" > ~/.ssh/rosetta_deploy_key
chmod 600 ~/.ssh/rosetta_deploy_key
# GitHub's published SSH host key (https://api.github.com/meta).
echo 'github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl' >> ~/.ssh/known_hosts
git config --global core.sshCommand 'ssh -i ~/.ssh/rosetta_deploy_key -o IdentitiesOnly=yes'
git config --global url."git@github.com:sebrandon1/rosetta".insteadOf "https://github.com/sebrandon1/rosetta"
