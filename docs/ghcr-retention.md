# GHCR retention

The workflow runs the official
[Snok Container Retention Policy action v3.1.0](https://github.com/snok/container-retention-policy/releases/tag/v3.1.0).
Scheduled runs select untagged dashboard package versions older than 30 days.
The workflow applies a successful selection after verification.

Each successful preview is checked automatically against the current package
inventory and registry. Current tags and the manifests they reference define
which releases are protected. The check also protects references from any
other version that will remain in the package. Any candidate that has gained a
tag or is reachable from a retained manifest blocks the entire batch.

Snok targets GHCR package version IDs. It does not delete layer blobs directly.
A retained image continues to reference its layers even if a candidate uses
the same layers. A candidate that is itself a referenced manifest blocks the
batch. The verifier gives Snok an exclusion list containing every known version
outside the verified candidate set. A final inventory check confirms that only
the approved versions disappeared. Docker publishing and retention share a
concurrency lock to prevent the repository's image builds from changing the
package between verification and deletion.

## Verify and apply in a disposable package

1. Reproduce [the previous pull outage](https://github.com/heckenmann/docker-swarm-dashboard/issues/339)
   in a public `ghcr-retention-test-*` package owned by `heckenmann`. Use a
   multi-platform index tagged `master` and `latest`, untagged child manifests,
   and a separate orphan image. Allow the images to age for one hour.
2. Stop all other writers to that package, including restores and retags. Run
   the workflow manually with the test package name and review the exact
   candidate IDs in Snok's preview log. A preview run never deletes versions.
3. After reviewing the preview, run the workflow again from the same revision
   of `master`, with the same test package and the successful first-attempt
   preview's run ID (no more than 24 hours old). The check reads Snok's
   candidate IDs from that run and verifies them against the current package
   inventory, retained manifest trees (including untagged indexes), and
   referrers. A missing or used candidate blocks the entire batch. The check
   reads the inventory again before passing the exclusions to Snok.
4. The reviewed run deletes only the verified versions and checks the final
   inventory. Test fresh pulls for both `linux/amd64` and `linux/arm64`.

Snok does not accept an exact apply list, so the workflow uses its digest
exclusion list. Test packages must have no concurrent writers and must never
contain release images. The one-hour cutoff also excludes new uploads. On the
production package, tagged releases and every image referenced by a retained
release manifest are protected by the verification step.

## Release tags and latest

The publish workflow keeps the existing version and per-architecture tags,
as well as the moving `master` tag. Only a **push** of a stable version in
canonical `MAJOR.MINOR.PATCH` form (no prefix, leading zeros, or suffix) can
advance `latest`. It publishes the versioned multi-platform index first. Both
Linux architectures must report that version, and both architectures in the
current `latest` must agree on their stable version. The workflow compares
versions numerically, skips older or equal candidates, and copies a newer
version's exact index by digest. If `latest` is missing or cannot be verified,
the versioned release stays available and automatic promotion stops.

For an intentional rollback, pin deployments to the known-good version or
digest. Do not retry an old release workflow to roll back. If the shared
`latest` tag itself must be restored, a maintainer must do it explicitly while
all other package writers (including publishing and retention) are quiescent.
The same applies when repairing a missing or invalid `latest`: restore a
verified versioned multi-platform index, then retry promotion.

### One-time publisher cutover

GitHub Actions reruns use the original workflow revision. The new publisher is
in `.github/workflows/docker-release-publish.yml`. The old path stays present
but inert, so a maintainer can permanently disable its original workflow
(ID `18021285`), not just remove its triggers.

1. Once both Docker PR checks on the replacement workflow are green, disable the
   original with `gh workflow disable 18021285 --repo heckenmann/docker-swarm-dashboard`.
   [GitHub blocks reruns of disabled workflows](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/disable-and-enable-workflows).
2. Let any old runs already started or queued finish, or cancel them explicitly.
   The replacement checks once, before either architecture build, that the old workflow is manually disabled and idle
   before logging into GHCR. Leave the old workflow disabled after merging.
3. Before cutting a release, review the [package's write access](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility).
   Remove unused publisher access and disable any separate automated writer.
   Preserve package visibility, normal pulls, and the retention workflow's
   existing credentials. Maintainer restores must remain coordinated with the
   publisher and retention workflows; do not enable the retired workflow.

The Actions lock covers this repository's publisher and retention workflow.
Both workflows use `queue: max` so up to 100 runs can wait without displacing
earlier releases. Check for cancelled runs after larger bursts. PR builds use
a separate group per PR and cancel superseded builds.
The publisher also checks the previous digest immediately before promoting
and verifies the resulting digest afterwards. This detects drift but is not
an atomic compare-and-set. A client with separate GHCR write access can still
change the tag outside this lock. Restrict write access rather than treating
these checks as a registry permission boundary.
