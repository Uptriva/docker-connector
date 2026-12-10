package docker

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type Client struct {
	host   string
	scheme string
	secure bool
	client *http.Client
}

func parseHost(host string) (scheme, address string, err error) {
	if strings.HasPrefix(host, "unix://") {
		return "unix", strings.TrimPrefix(host, "unix://"), nil
	}
	if strings.HasPrefix(host, "tcp://") {
		return "tcp", strings.TrimPrefix(host, "tcp://"), nil
	}
	if strings.HasPrefix(host, "http://") || strings.HasPrefix(host, "https://") {
		u, parseErr := url.Parse(host)
		if parseErr != nil {
			return "", "", parseErr
		}
		return "tcp", u.Host, nil
	}
	if strings.HasPrefix(host, "/") {
		return "unix", host, nil
	}
	return "", "", fmt.Errorf("unsupported docker host %q — use unix:///path/to.sock or tcp://host:port", host)
}

type TLSFiles struct {
	CA         string
	Cert       string
	Key        string
	SkipVerify bool
}

func NewClient(host string, tlsFiles TLSFiles) (*Client, error) {
	scheme, address, err := parseHost(host)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 50,
		IdleConnTimeout:     90 * time.Second,
	}
	secure := false
	if scheme == "unix" {
		socketPath := address
		transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "unix", socketPath)
		}
	} else {
		tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
		secure = tlsFiles.Cert != "" || tlsFiles.CA != "" || strings.HasPrefix(host, "https://")
		if secure {
			if tlsFiles.CA != "" {
				roots, err := x509.SystemCertPool()
				if err != nil || roots == nil {
					roots = x509.NewCertPool()
				}
				caData, err := os.ReadFile(tlsFiles.CA)
				if err != nil {
					return nil, fmt.Errorf("read tls ca: %w", err)
				}
				if !roots.AppendCertsFromPEM(caData) {
					return nil, fmt.Errorf("tls ca is invalid")
				}
				tlsConfig.RootCAs = roots
			}
			if tlsFiles.Cert != "" && tlsFiles.Key != "" {
				cert, err := tls.LoadX509KeyPair(tlsFiles.Cert, tlsFiles.Key)
				if err != nil {
					return nil, fmt.Errorf("load tls keypair: %w", err)
				}
				tlsConfig.Certificates = []tls.Certificate{cert}
			}
			if tlsFiles.SkipVerify {
				tlsConfig.InsecureSkipVerify = true
				tlsConfig.RootCAs = nil
			}
			transport.TLSClientConfig = tlsConfig
		}
	}
	return &Client{
		host:   address,
		scheme: scheme,
		secure: secure,
		client: &http.Client{Transport: transport},
	}, nil
}

func (c *Client) baseURL() string {
	if c.scheme == "unix" {
		return "http://localhost"
	}
	if c.secure {
		return "https://" + c.host
	}
	return "http://" + c.host
}

func (c *Client) DoRequest(ctx context.Context, path string, query url.Values) (*http.Response, error) {
	endpoint := c.baseURL() + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		_ = resp.Body.Close()
		msg := strings.TrimSpace(string(body))
		if msg == "" {
			msg = resp.Status
		}
		return nil, fmt.Errorf("docker api status %d: %s", resp.StatusCode, msg)
	}
	return resp, nil
}

func (c *Client) GetJSON(ctx context.Context, path string, query url.Values, target interface{}) error {
	resp, err := c.DoRequest(ctx, path, query)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(target)
}

func (c *Client) Ping(ctx context.Context) error {
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, err := c.DoRequest(reqCtx, "/_ping", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return nil
}
