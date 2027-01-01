// Package warm keeps the Cloud Run services warm: it finds the services with
// the label warm=true, and calls /health of each one.
package warm

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// tokenURL is the metadata server of Cloud Run. It gives a token of the
// service account of this service.
const tokenURL = "http://metadata.google.internal/computeMetadata/v1/instance/" +
	"service-accounts/default/token"

const (
	defaultProject = "mklv-infrastructure"
	defaultRegion  = "us-west1"
	// timeout bounds the request to one service. The discovery has no bound
	// of its own: the request timeout of Cloud Run ends it.
	timeout = 5 * time.Second
)

// The values of Result.Status.
const (
	OK     = "ok"
	Failed = "error"
)

// Result is the answer of one service.
type Result struct {
	Service string `json:"service"`
	URL     string `json:"url"`
	Status  string `json:"status"`
	// LatencyMs is nil for an answer with an HTTP error.
	LatencyMs *int64 `json:"latencyMs,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Config is the settings of a Warmer. The zero value is the production setup.
type Config struct {
	Project string
	Region  string
	HTTP    *http.Client
	Logger  *slog.Logger
}

// Warmer warms the services of one project and region.
type Warmer struct {
	list string
	http *http.Client
	log  *slog.Logger
}

// New returns a Warmer.
func New(c Config) *Warmer {
	return &Warmer{
		list: fmt.Sprintf(
			"https://run.googleapis.com/v2/projects/%s/locations/%s/services",
			cmp.Or(c.Project, defaultProject),
			cmp.Or(c.Region, defaultRegion),
		),
		http: cmp.Or(c.HTTP, http.DefaultClient),
		log:  cmp.Or(c.Logger, slog.Default()),
	}
}

type service struct {
	Name   string            `json:"name"`
	URI    string            `json:"uri"`
	Labels map[string]string `json:"labels"`
}

// Warm calls each labeled service at the same time. It fails only if the
// discovery fails. A service that does not answer is a result.
func (w *Warmer) Warm(ctx context.Context) ([]Result, error) {
	all, err := w.services(ctx)
	if err != nil {
		return nil, err
	}

	warmable := []service{}

	for _, s := range all {
		if s.Labels["warm"] == "true" {
			warmable = append(warmable, s)
		}
	}

	w.log.InfoContext(ctx, "found the services with the label warm=true", "count", len(warmable))

	results := make([]Result, len(warmable))

	var wg sync.WaitGroup
	for i, s := range warmable {
		wg.Go(func() { results[i] = w.warm(ctx, s) })
	}

	wg.Wait()

	return results, nil
}

// services lists the Cloud Run services with the Admin REST API.
func (w *Warmer) services(ctx context.Context) ([]service, error) {
	var token struct {
		AccessToken string `json:"access_token"`
	}

	status, _, err := w.get(ctx, tokenURL, http.Header{"Metadata-Flavor": {"Google"}}, &token)
	if err != nil {
		return nil, fmt.Errorf("get the access token: %w", err)
	}

	if !success(status) {
		return nil, fmt.Errorf("failed to get access token: %d", status)
	}

	var list struct {
		Services []service `json:"services"`
	}

	head := http.Header{
		"Authorization": {"Bearer " + token.AccessToken},
		"Content-Type":  {"application/json"},
	}

	status, body, err := w.get(ctx, w.list, head, &list)
	if err != nil {
		return nil, fmt.Errorf("list the services: %w", err)
	}

	if !success(status) {
		return nil, fmt.Errorf("list the services: Cloud Run API error %d: %s", status, body)
	}

	return list.Services, nil
}

// get reads the JSON answer of a URL into out. For an HTTP error it gives the
// body in place of it.
func (w *Warmer) get(
	ctx context.Context,
	at string,
	head http.Header,
	out any,
) (int, string, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
	if err != nil {
		return 0, "", err
	}

	r.Header = head

	resp, err := w.http.Do(r)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, "", err
	}

	if !success(resp.StatusCode) {
		return resp.StatusCode, string(body), nil
	}

	return resp.StatusCode, "", json.Unmarshal(body, out)
}

// warm calls /health of one service. It needs no token, because a service
// with the label is public.
func (w *Warmer) warm(ctx context.Context, s service) Result {
	out := Result{
		Service: s.Name[strings.LastIndexByte(s.Name, '/')+1:],
		URL:     s.URI + "/health",
		Status:  Failed,
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	status, err := w.health(ctx, out.URL)
	ms := int64(math.Round(float64(time.Since(start)) / float64(time.Millisecond)))

	switch {
	case err != nil:
		out.LatencyMs, out.Error = &ms, reason(err)
	case !success(status):
		out.Error = fmt.Sprintf("HTTP %d", status)
	default:
		out.Status, out.LatencyMs = OK, &ms
		w.log.InfoContext(ctx, "warmed a service", "service", out.Service, "latencyMs", ms)

		return out
	}

	w.log.ErrorContext(ctx, "failed to warm a service", "service", out.Service, "error", out.Error)

	return out
}

func (w *Warmer) health(ctx context.Context, at string) (int, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
	if err != nil {
		return 0, err
	}

	resp, err := w.http.Do(r)
	if err != nil {
		return 0, err
	}

	return resp.StatusCode, resp.Body.Close()
}

// reason returns the text of an error without the URL, which the result
// already has.
func reason(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "The signal has been aborted"
	}

	if e, ok := errors.AsType[*url.Error](err); ok {
		err = e.Err
	}

	return err.Error()
}

func success(status int) bool { return status >= 200 && status < 300 }
