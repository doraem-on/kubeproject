# kubeproject

A multi-cloud container image vulnerability aggregator, built as a real
consumer of [kubescape](https://github.com/kubescape/kubescape)'s
`pkg/imagescan` Go library — specifically its AWS ECR, Azure ACR, and GCP
Artifact Registry adaptors.

This exists for two reasons: it's a genuinely useful small tool (one
dashboard across three registries' vulnerability scan results instead of
three separate consoles), and it's a way to exercise those adaptors as an
actual external caller. They're recent additions to kubescape and, as of
this writing, aren't wired into kubescape's own CLI at all — so real usage
here is likely to surface real bugs. Any genuine issue found this way is
tracked in [GENUINE_ISSUES.md](./GENUINE_ISSUES.md) as it's discovered,
with a real repro, not a hypothetical one.

## What it does

- Scans a configured (or cluster-discovered) list of images across AWS ECR,
  Azure ACR, and/or GCP Artifact Registry, using kubescape's own adaptor
  code — not a reimplementation.
- Aggregates vulnerability counts by severity per image.
- Optionally discovers images to scan by listing pods in a real Kubernetes
  cluster instead of a static list, via `clusterWatch` in the config.
- Serves the results on a small dashboard + a JSON API.

## Architecture

```
cmd/kubeproject/         entrypoint: scan loop + HTTP server
internal/config/         YAML config loading
internal/scanner/         wraps imagescan.IContainerImageVulnerabilityAdaptor
                           for AWS/Azure/GCP behind one interface
internal/clusterwatcher/  lists real cluster pods, classifies image refs by
                           registry, turns them into scan targets
internal/store/          in-memory latest-result store
internal/api/            REST API + static dashboard server
web/                     dashboard (vanilla HTML/JS, polls the API)
deploy/k8s/              Deployment, RBAC, and a sample workload manifest
```

Cloud credentials are **never** read from kubeproject's own config file —
every adaptor authenticates via its provider's standard ambient credential
chain (AWS shared config/env vars, Azure `DefaultAzureCredential`, GCP
Application Default Credentials). This matches how kubescape's own CLI
expects these adaptors to be used.

## Setting up real cloud access

**AWS ECR** (genuinely free tier):
```
aws configure                      # paste your access key / secret / region
aws ecr create-repository --repository-name test-image --image-scanning-configuration scanOnPush=true
docker pull alpine && docker tag alpine:latest <account-id>.dkr.ecr.<region>.amazonaws.com/test-image:latest
aws ecr get-login-password | docker login --username AWS --password-stdin <account-id>.dkr.ecr.<region>.amazonaws.com
docker push <account-id>.dkr.ecr.<region>.amazonaws.com/test-image:latest
```
Basic scanning (Clair-based) runs automatically on push and is free.

**Azure ACR** — vulnerability data requires Microsoft Defender for
Containers enabled on the subscription (usually a free trial period, not
permanently free):
```
az login
az acr create -n <name> -g <resource-group> --sku Basic
# Enable Defender for Containers in Microsoft Defender for Cloud in the portal.
az acr login -n <name> && docker push <name>.azurecr.io/test-image:latest
```

**GCP Artifact Registry** (new-account credit covers this):
```
gcloud init
gcloud services enable artifactregistry.googleapis.com containerscanning.googleapis.com
gcloud artifacts repositories create test-repo --repository-format=docker --location=<region>
gcloud auth configure-docker <region>-docker.pkg.dev
docker push <region>-docker.pkg.dev/<project>/test-repo/test-image:latest
```

## Running locally

```
cp config.example.yaml config.yaml   # edit with your real registry/images
go run ./cmd/kubeproject --config config.yaml
```

Then open http://localhost:8080.

## Running against a real cluster

```
kind create cluster   # or use an existing cluster context
# Edit deploy/k8s/sample-workload.yaml with a real image reference, then:
kubectl apply -f deploy/k8s/sample-workload.yaml
```
Set `clusterWatch.enabled: true` in your config, point `kubeContext` at
your cluster, and kubeproject will discover that pod's image automatically
instead of (or alongside) any static `targets`.

## Docker

```
docker build -t kubeproject:local .
docker compose up
```

## Deploying into the cluster itself

```
kubectl apply -f deploy/k8s/rbac.yaml
kubectl apply -f deploy/k8s/deployment.yaml
```
Cloud credentials should be supplied via a mounted Secret + env vars (see
the commented-out example in `deploy/k8s/deployment.yaml`), never baked
into the image or checked into this repo.
