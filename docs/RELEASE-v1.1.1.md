# Plex Music v1.1.1 — relocatable app folder

- Works from either app folder. On Q2 Pod 2.0.6 and later the App Store can keep Plex Music in `.q2/apps/plex/` instead of `.plex/` at the card's root (`relocatable=1`). Settings, queue and the sealed Vault login move with it; Vault already accepts apps in `.q2/apps/`.
- Offline favourites stay in `PlexMusic` at the card's root wherever the app lives. Before, Plex looked for that folder next to its own, which would have been inside `.q2/apps/` after a move.

## Install

Extract `q2-plex-v1.1.1.zip` to the microSD root. Merge the hidden `.plex` folder and keep your saved settings, queue and PlexMusic downloads. Restart the Q2 and open **Streaming → Plex Music**.

Unofficial Plex client. Icon artwork by selfh.st/icons (CC BY 4.0).
