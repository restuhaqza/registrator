# Staging Releases

Don't wait for maintainers to cut a release! You can stage a release at any time
using GitHub. Just open a PR against the release branch from master. If merged,
the Release workflow builds the image, pushes it to `ghcr.io/<repository>` as
`latest` and the version tag, and runs `make release`, which creates the GitHub
release for the version in `VERSION` and uploads the image tarball.

Please be sure to bump the version and update CHANGELOG.md and include your
changelog text in the PR body.
