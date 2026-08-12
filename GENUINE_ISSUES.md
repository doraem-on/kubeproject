# Genuine issues found through real use

This file tracks bugs actually discovered by running kubeproject against
real cloud registries — not a static code read. Each entry below is only
added after being reproduced against a live provider, with the exact
request/response or error text that triggered it.

Nothing has been filed yet — this project just started. Entries will look
like:

```
## <short title>

- **Where**: kubescape/pkg/imagescan/<file>.go
- **Provider**: AWS ECR | Azure ACR | GCP Artifact Registry
- **Repro**: exact steps/config that triggered it against a real registry
- **Observed**: actual output/error, verbatim
- **Expected**: what should have happened instead
- **Status**: not yet filed / filed as kubescape#<n> / fixed locally
```
