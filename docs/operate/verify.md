# Verify images

CI signs every image it publishes to `ghcr.io/harville-labs/hatch/{api,gateway,workspace,docker,desktop}` with [cosign](https://docs.sigstore.dev/cosign/) keyless signing. There is no key to download: the signature's certificate names the GitHub Actions workflow and the Git ref that built the image, and Sigstore's public transparency log records it. Each image also carries an SBOM and a SLSA provenance attestation from BuildKit.

## Check the signature

With cosign v3 or later, check that a release's image was signed by hatch's CI workflow for that release's tag:

```sh
cosign verify ghcr.io/harville-labs/hatch/api:v0.1.0 \
  --certificate-identity https://github.com/Harville-Labs/hatch/.github/workflows/ci.yml@refs/tags/v0.1.0 \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

For an image built from `main`, the identity names the branch instead:

```sh
cosign verify ghcr.io/harville-labs/hatch/api:latest \
  --certificate-identity https://github.com/Harville-Labs/hatch/.github/workflows/ci.yml@refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

Swap `api` for `gateway`, `workspace`, `docker` or `desktop` to check another image. For a `main` build, swap the tag `latest` for `sha-<commit>` to check one commit's image. cosign prints the verified signatures as JSON, with the commit in `githubWorkflowSha`, and exits non-zero if no signature matches. A signature from any other repository, workflow, branch, or tag doesn't match.

To check all five images of a release:

```sh
for image in api gateway workspace docker desktop; do
  cosign verify "ghcr.io/harville-labs/hatch/$image:v0.1.0" \
    --certificate-identity https://github.com/Harville-Labs/hatch/.github/workflows/ci.yml@refs/tags/v0.1.0 \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com || echo "FAILED: $image"
done
```

To run exactly what you checked, verify and deploy the digest rather than the tag, as in `ghcr.io/harville-labs/hatch/api@sha256:<digest>`. A tag can move; a digest can't.

## Read the SBOM and provenance

The SBOM lists the packages in the image. The provenance records the build: the Dockerfile, its build arguments, the base images by digest, and the commit.

```sh
docker buildx imagetools inspect ghcr.io/harville-labs/hatch/api:latest --format '{{ json .SBOM }}'
docker buildx imagetools inspect ghcr.io/harville-labs/hatch/api:latest --format '{{ json .Provenance }}'
```

These attestations are stored beside the image and aren't signed by cosign. Their digests are in the signed image index, so a verified digest pins them too.

!!! note "What ran"
    The signing and attestations run in CI's `publish` job on `main` and on `v*` tags. The commands on this page weren't run against a published image before this page was written.
