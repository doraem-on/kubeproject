// Package clusterwatcher discovers container images referenced by running
// pods in a real Kubernetes cluster and classifies them by cloud registry,
// so they can be handed to the scanner without any static config.
package clusterwatcher

import (
	"context"
	"fmt"
	"regexp"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/doraem-on/kubeproject/internal/config"
)

// registryPattern matches one cloud provider's image-reference shape and
// captures the registry host, repository path, tag, and digest.
type registryPattern struct {
	provider config.Provider
	re       *regexp.Regexp
}

// These intentionally only cover the three registry shapes kubescape's
// pkg/imagescan adaptors support today (AWS ECR, Azure ACR, GCP Artifact
// Registry) — anything else (docker.io, quay.io, ghcr.io, classic gcr.io,
// etc.) is skipped, since there's no adaptor to scan it with.
var patterns = []registryPattern{
	{config.ProviderAWS, regexp.MustCompile(`^(?P<registry>\d+\.dkr\.ecr\.[a-z0-9-]+\.amazonaws\.com)/(?P<repo>[^:@]+)(?::(?P<tag>[^@]+))?(?:@(?P<digest>.+))?$`)},
	{config.ProviderAzure, regexp.MustCompile(`^(?P<registry>[a-zA-Z0-9]+\.azurecr\.io)/(?P<repo>[^:@]+)(?::(?P<tag>[^@]+))?(?:@(?P<digest>.+))?$`)},
	{config.ProviderGCP, regexp.MustCompile(`^(?P<registry>[a-z0-9-]+-docker\.pkg\.dev)/(?P<repo>[^:@]+)(?::(?P<tag>[^@]+))?(?:@(?P<digest>.+))?$`)},
}

// classifyImage matches an image reference (as it appears in a pod spec,
// e.g. "123456789012.dkr.ecr.us-east-1.amazonaws.com/test-image:latest")
// against the known cloud-registry shapes. ok is false for anything that
// doesn't match a supported provider.
func classifyImage(imageRef string) (provider config.Provider, registry string, image config.Image, ok bool) {
	for _, p := range patterns {
		m := p.re.FindStringSubmatch(imageRef)
		if m == nil {
			continue
		}
		groups := map[string]string{}
		for i, name := range p.re.SubexpNames() {
			if name != "" && i < len(m) {
				groups[name] = m[i]
			}
		}
		tag := groups["tag"]
		if tag == "" && groups["digest"] == "" {
			tag = "latest"
		}
		return p.provider, groups["registry"], config.Image{
			Repository: groups["repo"],
			Tag:        tag,
			Hash:       groups["digest"],
		}, true
	}
	return "", "", config.Image{}, false
}

// Watcher discovers scan targets by listing pods in a real cluster.
type Watcher struct {
	clientset *kubernetes.Clientset
	namespace string
}

// New builds a Watcher from a kubeconfig context name (empty = current
// context). namespace empty means all namespaces the caller's RBAC allows.
func New(kubeContext, namespace string) (*Watcher, error) {
	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	overrides := &clientcmd.ConfigOverrides{}
	if kubeContext != "" {
		overrides.CurrentContext = kubeContext
	}

	restConfig, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, overrides).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("loading kubeconfig: %w", err)
	}

	clientset, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		return nil, fmt.Errorf("building kubernetes client: %w", err)
	}

	return &Watcher{clientset: clientset, namespace: namespace}, nil
}

// DiscoverTargets lists every pod's containers, classifies each image
// reference by cloud registry, and groups them into scan targets — one
// Target per (provider, registry) pair, with de-duplicated images.
func (w *Watcher) DiscoverTargets(ctx context.Context) ([]config.Target, error) {
	pods, err := w.clientset.CoreV1().Pods(w.namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing pods: %w", err)
	}

	type targetKey struct {
		provider config.Provider
		registry string
	}
	seen := map[targetKey]map[string]config.Image{} // targetKey -> imageKey -> Image

	for _, pod := range pods.Items {
		containers := make([]corev1.Container, 0, len(pod.Spec.Containers)+len(pod.Spec.InitContainers))
		containers = append(containers, pod.Spec.Containers...)
		containers = append(containers, pod.Spec.InitContainers...)

		for _, c := range containers {
			provider, registry, image, ok := classifyImage(c.Image)
			if !ok {
				continue // not one of the three supported cloud registries
			}

			tk := targetKey{provider: provider, registry: registry}
			if seen[tk] == nil {
				seen[tk] = map[string]config.Image{}
			}
			seen[tk][image.Repository+":"+image.Tag+"@"+image.Hash] = image
		}
	}

	targets := make([]config.Target, 0, len(seen))
	for tk, images := range seen {
		t := config.Target{Provider: tk.provider, Registry: tk.registry}
		for _, img := range images {
			t.Images = append(t.Images, img)
		}
		targets = append(targets, t)
	}

	return targets, nil
}
