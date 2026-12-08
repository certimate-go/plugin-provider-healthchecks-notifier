package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/certimate-go/certimate/pkg/plugin"
)

type accessConfig struct {
	PingURL string `json:"pingUrl"`
}

type optionsConfig struct {
	Signal string `json:"signal"`
}

func (*server) Process(ctx context.Context, req *plugin.Request, _ *slog.Logger) (*plugin.Result, error) {
	var access accessConfig
	if req.AccessConfigJSON != "" {
		if err := json.Unmarshal([]byte(req.AccessConfigJSON), &access); err != nil {
			return nil, errors.New("invalid notification access configuration")
		}
	}
	var options optionsConfig
	if req.ExtendedConfigJSON != "" {
		if err := json.Unmarshal([]byte(req.ExtendedConfigJSON), &options); err != nil {
			return nil, errors.New("invalid notification config configuration")
		}
	}

	if strings.TrimSpace(access.PingURL) == "" {
		return nil, errors.New("pingUrl is required")
	}

	if err := notify(ctx, access, options, req.Notify.Subject, req.Notify.Message); err != nil {
		return nil, err
	}
	return &plugin.Result{Notify: &plugin.NotifyResult{}}, nil
}

func notify(ctx context.Context, access accessConfig, options optionsConfig, subject, message string) error {
	endpoint, err := parseURL(access.PingURL)
	if err != nil {
		return err
	}
	switch options.Signal {
	case "success":
	case "fail":
		endpoint = endpoint.JoinPath("fail")
	case "", "log":
		endpoint = endpoint.JoinPath("log")
	default:
		return errors.New("invalid Healthchecks signal")
	}
	body, err := send(ctx, http.MethodPost, endpoint.String(), "text/plain; charset=utf-8", strings.NewReader(subject+"\n\n"+message), nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(body)) != "OK" {
		return errors.New("Healthchecks did not acknowledge the ping")
	}
	return nil
}

var client = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func send(ctx context.Context, method, endpoint, contentType string, body io.Reader, headers http.Header) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, errors.New("invalid notification URL")
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}

	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("request to provider failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("provider returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return nil, errors.New("failed to read provider response")
	}
	return data, nil
}

func parseURL(raw string) (*url.URL, error) {
	endpoint, err := url.Parse(raw)
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") ||
		endpoint.Hostname() == "" || endpoint.User != nil || endpoint.Fragment != "" {
		return nil, errors.New("notification URL must be an HTTP or HTTPS URL without user information or a fragment")
	}
	return endpoint, nil
}
