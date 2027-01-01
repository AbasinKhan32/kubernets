package kube

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type Config struct {
	APIURL      string
	BearerToken string
	CAFile      string
}

type Snapshot struct {
	ClusterName string       `json:"cluster_name"`
	CollectedAt time.Time    `json:"collected_at"`
	Nodes       []Node       `json:"nodes"`
	Pods        []Pod        `json:"pods"`
	Deployments []Deployment `json:"deployments"`
	Events      []Event      `json:"events"`
}

type Node struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Ready  bool   `json:"ready"`
}

type Pod struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Phase     string `json:"phase"`
	Ready     bool   `json:"ready"`
	Reason    string `json:"reason,omitempty"`
}

type Deployment struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Desired   int32  `json:"desired"`
	Ready     int32  `json:"ready"`
	Available int32  `json:"available"`
	Updated   int32  `json:"updated"`
}

type Event struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Reason    string `json:"reason"`
	Type      string `json:"type"`
	Count     int32  `json:"count"`
	Message   string `json:"message"`
}

type Client struct {
	apiURL string
	token  string
	http   *http.Client
}

func ConfigFromEnv() (Config, error) {
	cfg := Config{
		APIURL:      strings.TrimRight(strings.TrimSpace(os.Getenv("KUBERNETES_API_URL")), "/"),
		BearerToken: strings.TrimSpace(os.Getenv("KUBERNETES_BEARER_TOKEN")),
		CAFile:      strings.TrimSpace(os.Getenv("KUBERNETES_CA_FILE")),
	}
	if cfg.APIURL == "" {
		return Config{}, errors.New("KUBERNETES_API_URL is required")
	}
	if cfg.BearerToken == "" {
		return Config{}, errors.New("KUBERNETES_BEARER_TOKEN is required")
	}
	apiURL, err := url.ParseRequestURI(cfg.APIURL)
	if err != nil {
		return Config{}, fmt.Errorf("invalid KUBERNETES_API_URL: %w", err)
	}
	if apiURL.Scheme != "https" &&
		!(apiURL.Scheme == "http" && (apiURL.Hostname() == "localhost" || apiURL.Hostname() == "127.0.0.1")) {
		return Config{}, errors.New("KUBERNETES_API_URL must use HTTPS except for localhost testing")
	}
	return cfg, nil
}

func New(cfg Config) (*Client, error) {
	if cfg.APIURL == "" || cfg.BearerToken == "" {
		return nil, errors.New("kubernetes API URL and bearer token are required")
	}
	apiURL, err := url.ParseRequestURI(cfg.APIURL)
	if err != nil {
		return nil, fmt.Errorf("invalid Kubernetes API URL: %w", err)
	}
	if apiURL.Scheme != "https" &&
		!(apiURL.Scheme == "http" && (apiURL.Hostname() == "localhost" || apiURL.Hostname() == "127.0.0.1")) {
		return nil, errors.New("Kubernetes API URL must use HTTPS except for localhost testing")
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read Kubernetes CA: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("Kubernetes CA file contains no valid certificates")
		}
		tlsConfig.RootCAs = pool
	}
	return &Client{
		apiURL: strings.TrimRight(cfg.APIURL, "/"),
		token:  cfg.BearerToken,
		http: &http.Client{
			Timeout:   20 * time.Second,
			Transport: &http.Transport{TLSClientConfig: tlsConfig},
		},
	}, nil
}

func (c *Client) Collect(ctx context.Context, clusterName string) (Snapshot, error) {
	snapshot := Snapshot{ClusterName: clusterName, CollectedAt: time.Now().UTC()}

	var nodeList struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Status struct {
				Conditions []struct {
					Type   string `json:"type"`
					Status string `json:"status"`
				} `json:"conditions"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := c.get(ctx, "/api/v1/nodes", &nodeList); err != nil {
		return Snapshot{}, err
	}
	for _, item := range nodeList.Items {
		ready := false
		status := "Unknown"
		for _, condition := range item.Status.Conditions {
			if condition.Type == "Ready" {
				ready = condition.Status == "True"
				status = map[bool]string{true: "Ready", false: "NotReady"}[ready]
			}
		}
		snapshot.Nodes = append(snapshot.Nodes, Node{Name: item.Metadata.Name, Status: status, Ready: ready})
	}

	var namespaceList struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if err := c.get(ctx, "/api/v1/namespaces", &namespaceList); err != nil {
		return Snapshot{}, err
	}
	for _, namespace := range namespaceList.Items {
		name := namespace.Metadata.Name

		var podList struct {
			Items []struct {
				Metadata struct {
					Name string `json:"name"`
				} `json:"metadata"`
				Status struct {
					Phase      string `json:"phase"`
					Reason     string `json:"reason"`
					Conditions []struct {
						Type   string `json:"type"`
						Status string `json:"status"`
					} `json:"conditions"`
				} `json:"status"`
			} `json:"items"`
		}
		if err := c.get(ctx, "/api/v1/namespaces/"+url.PathEscape(name)+"/pods", &podList); err != nil {
			return Snapshot{}, err
		}
		for _, item := range podList.Items {
			ready := false
			for _, condition := range item.Status.Conditions {
				if condition.Type == "Ready" {
					ready = condition.Status == "True"
				}
			}
			snapshot.Pods = append(snapshot.Pods, Pod{
				Namespace: name,
				Name:      item.Metadata.Name,
				Phase:     item.Status.Phase,
				Ready:     ready,
				Reason:    item.Status.Reason,
			})
		}

		var deploymentList struct {
			Items []struct {
				Metadata struct {
					Name string `json:"name"`
				} `json:"metadata"`
				Spec struct {
					Replicas *int32 `json:"replicas"`
				} `json:"spec"`
				Status struct {
					ReadyReplicas     int32 `json:"readyReplicas"`
					AvailableReplicas int32 `json:"availableReplicas"`
					UpdatedReplicas   int32 `json:"updatedReplicas"`
				} `json:"status"`
			} `json:"items"`
		}
		if err := c.get(ctx, "/apis/apps/v1/namespaces/"+url.PathEscape(name)+"/deployments", &deploymentList); err != nil {
			return Snapshot{}, err
		}
		for _, item := range deploymentList.Items {
			desired := int32(1)
			if item.Spec.Replicas != nil {
				desired = *item.Spec.Replicas
			}
			snapshot.Deployments = append(snapshot.Deployments, Deployment{
				Namespace: name,
				Name:      item.Metadata.Name,
				Desired:   desired,
				Ready:     item.Status.ReadyReplicas,
				Available: item.Status.AvailableReplicas,
				Updated:   item.Status.UpdatedReplicas,
			})
		}

		var eventList struct {
			Items []struct {
				Metadata struct {
					Name string `json:"name"`
				} `json:"metadata"`
				Reason  string `json:"reason"`
				Type    string `json:"type"`
				Count   int32  `json:"count"`
				Message string `json:"message"`
			} `json:"items"`
		}
		if err := c.get(ctx, "/api/v1/namespaces/"+url.PathEscape(name)+"/events", &eventList); err != nil {
			return Snapshot{}, err
		}
		for _, item := range eventList.Items {
			snapshot.Events = append(snapshot.Events, Event{
				Namespace: name,
				Name:      item.Metadata.Name,
				Reason:    item.Reason,
				Type:      item.Type,
				Count:     item.Count,
				Message:   item.Message,
			})
		}
	}

	return snapshot, nil
}

func (c *Client) get(ctx context.Context, path string, dst any) error {
	if strings.Contains(path, "/secrets") {
		return errors.New("secret collection is forbidden")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Kubernetes API %s returned %s", path, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		return fmt.Errorf("decode Kubernetes API %s: %w", path, err)
	}
	return nil
}
