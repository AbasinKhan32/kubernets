package delivery

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/hamadalikhan8770/kubernets/services/collector/contract"
)

const (
	snapshotPath        = "/api/v1/collector/snapshots"
	maxResponseBodySize = 64 << 10
)

type Config struct {
	APIURL         string
	Token          string
	CAFile         string
	AllowLocalHTTP bool
}

type Client struct {
	endpoint string
	token    string
	http     *http.Client
}

type DeliveryError struct {
	StatusCode int
	Retryable  bool
}

func (e *DeliveryError) Error() string {
	if e.StatusCode != 0 {
		return fmt.Sprintf("snapshot API returned HTTP %d", e.StatusCode)
	}
	return "snapshot API request failed"
}

func ConfigFromEnv() (Config, error) {
	cfg := Config{
		APIURL: strings.TrimSpace(os.Getenv("KUBESERVICE_API_URL")),
		Token:  strings.TrimSpace(os.Getenv("KUBESERVICE_COLLECTOR_TOKEN")),
		CAFile: strings.TrimSpace(os.Getenv("KUBESERVICE_API_CA_FILE")),
		AllowLocalHTTP: strings.EqualFold(
			strings.TrimSpace(os.Getenv("KUBESERVICE_ALLOW_INSECURE_HTTP")), "true"),
	}
	if cfg.Token == "" {
		tokenFile := strings.TrimSpace(os.Getenv("KUBESERVICE_COLLECTOR_TOKEN_FILE"))
		if tokenFile != "" {
			token, err := os.ReadFile(tokenFile)
			if err != nil {
				return Config{}, errors.New("unable to read collector credential file")
			}
			cfg.Token = strings.TrimSpace(string(token))
		}
	}
	if cfg.APIURL == "" {
		return Config{}, errors.New("KUBESERVICE_API_URL is required")
	}
	if cfg.Token == "" {
		return Config{}, errors.New("collector credential is required")
	}
	return cfg, nil
}

func New(cfg Config) (*Client, error) {
	base, err := url.Parse(strings.TrimSpace(cfg.APIURL))
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" ||
		base.Fragment != "" || (base.Path != "" && base.Path != "/") {
		return nil, errors.New("invalid KUBESERVICE_API_URL")
	}
	if base.Scheme != "https" && !allowedLocalHTTP(base, cfg.AllowLocalHTTP) {
		return nil, errors.New("KUBESERVICE_API_URL must use HTTPS except for explicit local development")
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("collector credential is required")
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if cfg.CAFile != "" {
		caPEM, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, errors.New("unable to read KubeService API CA file")
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(caPEM) {
			return nil, errors.New("KubeService API CA file contains no valid certificates")
		}
		tlsConfig.RootCAs = pool
	}
	base.Path = snapshotPath
	base.RawPath = ""
	return &Client{
		endpoint: base.String(),
		token:    strings.TrimSpace(cfg.Token),
		http: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: tlsConfig,
			},
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func allowedLocalHTTP(parsed *url.URL, explicitlyEnabled bool) bool {
	if parsed.Scheme != "http" {
		return false
	}
	host := parsed.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return explicitlyEnabled && host == "api"
}

func (c *Client) Submit(ctx context.Context, snapshot contract.Snapshot) error {
	if err := snapshot.Validate(); err != nil {
		return errors.New("invalid snapshot")
	}
	body, err := json.Marshal(snapshot)
	if err != nil || len(body) > contract.MaxSnapshotBytes {
		return errors.New("snapshot exceeds delivery size limit")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("unable to create snapshot API request")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Idempotency-Key", snapshot.CollectionID)
	response, err := c.http.Do(req)
	if err != nil {
		return &DeliveryError{Retryable: true}
	}
	defer response.Body.Close()
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBodySize+1))
		if err != nil || len(responseBody) > maxResponseBodySize {
			return &DeliveryError{StatusCode: response.StatusCode, Retryable: true}
		}
		return nil
	}
	retryable := response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500
	return &DeliveryError{StatusCode: response.StatusCode, Retryable: retryable}
}
