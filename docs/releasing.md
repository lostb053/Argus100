# Releasing

Pushing a tag such as `v1.7.0` tests, builds, signs and publishes everything. GitHub Actions does all of it, with keys from the repository's secrets.

| Secret | Signs | Checked by |
| --- | --- | --- |
| `SIGNING_KEYSTORE_BASE64` and the other `SIGNING_` ones | the Android app | Android, with every update |
| `RELEASE_SIGNING_KEY` | `SHA256SUMS.txt`, and with it every file of the release | the agent, before it installs an update |

GitHub also vouches for where each file was built. Anybody can check that:

```sh
gh attestation verify argus-agent-linux-amd64 --repo lostb053/Argus100
```

## The agent's release key

It is made once. In Git Bash, which has `openssl`, with the [GitHub CLI](https://cli.github.com) signed in:

```sh
openssl genpkey -algorithm ed25519 | tr -d '\r' > argus-release.pem
gh secret set RELEASE_SIGNING_KEY --repo lostb053/Argus100 < argus-release.pem
openssl pkey -in argus-release.pem -pubout | tr -d '\r'
```

`tr` takes out the Windows line endings that Git Bash's `openssl` writes.

The last line prints the public half, which belongs into `agent/internal/update/release.pub`. Keep `argus-release.pem` in a password manager and delete the file. Never commit it.

A release without the secret, or with one that doesn't fit `release.pub`, stops before anything is published. Agents only take updates signed with the key they were built with. So if the key is ever lost or gets into the wrong hands, make a new one, and have everybody install the next version by hand once.
