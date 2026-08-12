// Package scanner drives kubescape's pkg/imagescan cloud adaptors (Azure,
// AWS ECR, GCP) as a real external consumer, one registry at a time.
package scanner

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/kubescape/kubescape/v3/pkg/imagescan"

	"github.com/doraem-on/kubeproject/internal/config"
)

// Result is the aggregated outcome of scanning one image.
type Result struct {
	Provider        config.Provider `json:"provider"`
	Registry        string          `json:"registry"`
	Repository      string          `json:"repository"`
	Tag             string          `json:"tag,omitempty"`
	Hash            string          `json:"hash,omitempty"`
	ScannedAt       time.Time       `json:"scannedAt"`
	IsScanAvailable bool            `json:"isScanAvailable"`
	LastScanDate    time.Time       `json:"lastScanDate,omitzero"`
	Error           string          `json:"error,omitempty"`
	Critical        int             `json:"critical"`
	High            int             `json:"high"`
	Medium          int             `json:"medium"`
	Low             int             `json:"low"`
	Unknown         int             `json:"unknown"`
	TotalCVEs       int             `json:"totalCves"`
}

// key uniquely identifies an image within a registry for de-duplication.
func (r Result) key() string {
	if r.Hash != "" {
		return fmt.Sprintf("%s/%s@%s", r.Registry, r.Repository, r.Hash)
	}
	return fmt.Sprintf("%s/%s:%s", r.Registry, r.Repository, r.Tag)
}

// adaptorFor constructs a fresh imagescan.IContainerImageVulnerabilityAdaptor
// for the given provider. Each call returns a new instance since Login()
// binds an adaptor to a single registry/session.
func adaptorFor(p config.Provider) (imagescan.IContainerImageVulnerabilityAdaptor, error) {
	switch p {
	case config.ProviderAWS:
		return imagescan.NewAWSECRAdaptor(), nil
	case config.ProviderAzure:
		return imagescan.NewAzureAdaptor(), nil
	case config.ProviderGCP:
		return imagescan.NewGCPAdaptor(), nil
	default:
		return nil, fmt.Errorf("unknown provider %q", p)
	}
}

// ScanTarget logs into the target's registry using ambient cloud credentials
// (the AWS/Azure/GCP default credential chains — no explicit secrets are
// passed here on purpose) and scans every configured image.
func ScanTarget(ctx context.Context, t config.Target) ([]Result, error) {
	adaptor, err := adaptorFor(t.Provider)
	if err != nil {
		return nil, err
	}

	if err := adaptor.Login(ctx, t.Registry, imagescan.RegistryCredentials{}); err != nil {
		return nil, fmt.Errorf("login to %s (%s): %w", t.Registry, t.Provider, err)
	}
	defer func() {
		_ = adaptor.Destroy()
	}()

	ids := make([]imagescan.ContainerImageIdentifier, 0, len(t.Images))
	for _, img := range t.Images {
		ids = append(ids, imagescan.ContainerImageIdentifier{
			Registry:   t.Registry,
			Repository: img.Repository,
			Tag:        img.Tag,
			Hash:       img.Hash,
		})
	}

	statuses, statusErr := adaptor.GetImagesScanStatus(ctx, ids)
	reports, reportErr := adaptor.GetImagesVulnerabilities(ctx, ids)

	results := aggregate(t, statuses, reports)

	// Surface partial failures rather than swallowing them: if either call
	// errored, every result we do have is still returned, but callers can
	// see something went wrong for this target.
	if statusErr != nil {
		return results, fmt.Errorf("scan status for %s: %w", t.Registry, statusErr)
	}
	if reportErr != nil {
		return results, fmt.Errorf("vulnerabilities for %s: %w", t.Registry, reportErr)
	}

	return results, nil
}

func aggregate(t config.Target, statuses []imagescan.ContainerImageScanStatus, reports []imagescan.ContainerImageVulnerabilityReport) []Result {
	byKey := map[string]*Result{}

	for _, img := range t.Images {
		r := &Result{
			Provider:   t.Provider,
			Registry:   t.Registry,
			Repository: img.Repository,
			Tag:        img.Tag,
			Hash:       img.Hash,
			ScannedAt:  time.Now(),
		}
		byKey[r.key()] = r
	}

	for _, s := range statuses {
		r, ok := byKey[keyFor(t.Registry, s.ImageID)]
		if !ok {
			continue
		}
		r.IsScanAvailable = s.IsScanAvailable
		r.LastScanDate = s.LastScanDate
	}

	for _, rep := range reports {
		r, ok := byKey[keyFor(t.Registry, rep.ImageID)]
		if !ok {
			continue
		}
		for _, v := range rep.Vulnerabilities {
			r.TotalCVEs++
			switch v.Severity {
			case "Critical":
				r.Critical++
			case "High":
				r.High++
			case "Medium":
				r.Medium++
			case "Low", "Negligible":
				r.Low++
			default:
				r.Unknown++
			}
		}
	}

	out := make([]Result, 0, len(byKey))
	for _, r := range byKey {
		out = append(out, *r)
	}
	return out
}

func keyFor(registry string, id imagescan.ContainerImageIdentifier) string {
	if id.Hash != "" {
		return fmt.Sprintf("%s/%s@%s", registry, id.Repository, id.Hash)
	}
	return fmt.Sprintf("%s/%s:%s", registry, id.Repository, id.Tag)
}

// ScanAll runs ScanTarget for every target concurrently and collects every
// result plus every per-target error (partial failures don't abort the rest).
func ScanAll(ctx context.Context, targets []config.Target) ([]Result, []error) {
	var (
		mu      sync.Mutex
		results []Result
		errs    []error
		wg      sync.WaitGroup
	)

	for _, t := range targets {
		wg.Add(1)
		go func(t config.Target) {
			defer wg.Done()
			res, err := ScanTarget(ctx, t)

			mu.Lock()
			defer mu.Unlock()
			results = append(results, res...)
			if err != nil {
				errs = append(errs, err)
			}
		}(t)
	}

	wg.Wait()
	return results, errs
}
