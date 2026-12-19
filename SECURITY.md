# Security

## Report a problem

Do not open a public issue for a security problem.

Use GitHub private vulnerability reporting: open the **Security** tab of this repo, then choose **Report a vulnerability**. Say what the problem is, how to make it happen, and which version you run. `ck version` prints the version.

The owner answers within 7 days and tells you when a fix is out.

## Supported versions

Only the latest release gets security fixes. `ck update` installs it.

## Check a release file

Each archive of a release (`tar.gz` and `zip`) and `checksums.txt` has a GitHub artifact attestation. It proves that the release workflow of this repo built the file. To check a file:

```sh
gh attestation verify <file> --repo mohamed-rekiba/cloudkit-cli
```

Then compare the SHA-256 sum of the file with the line in `checksums.txt`. The install scripts and `ck update` make this comparison before they install anything. [docs/release.md](docs/release.md) describes the release.
