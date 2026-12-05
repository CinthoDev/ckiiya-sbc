# Update signing keys

Appliances install an update file only if it is signed by a key whose public
half is in this folder (it ships in the `ckiiya-sbc` package as
`/usr/share/ckiiya-sbc/update-keys/*.pub`).

Create the release key once, on a trusted computer:

    make ckiiya-sbc && bin/ckiiya-sbc update keygen

- Save the **private key** as the GitHub Actions secret `CKIIYA_UPDATE_KEY`
  (repository Settings > Secrets and variables > Actions), and keep a backup
  offline (password manager or an encrypted USB stick).
- Save the **public key** here as `release-<year>.pub` and commit it.

To rotate, add the new public key, release once (appliances then trust both),
switch the secret to the new private key, and remove the old public key in a
later release. If the private key is lost, appliances that only trust it must
be updated by hand (copy a new `.pub` into `/usr/share/ckiiya-sbc/update-keys/`).
