// Copyright IBM Corp. 2018, 2026
// SPDX-License-Identifier: MPL-2.0

package tfe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-tfe/v2/api/models"
)

const (
	configUploadAttempts = 3
	configUploadTimeout  = 10 * time.Minute
	configUploadDrain    = 8 << 10
)

// Keep credential-bearing uploads out of the API middleware and off transports
// that callers can configure or replace.
var defaultConfigUploadClient = &http.Client{
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// UploadConfig sends a tar.gz archive to the upload URL returned when the
// configuration version was created. It does not create the version or wait
// for it to be ready.
//
// src must contain size bytes of compressed archive data starting at offset
// zero (size must be positive). UploadConfig can reread that range on retry
// without changing the source's read position. Keep src open and unchanged
// until UploadConfig returns. UploadConfig does not close src. Reads must
// return promptly; a context deadline cannot interrupt a blocked ReadAt.
//
// UploadConfig requires HTTPS and does not follow redirects. It uses system
// TLS trust and environment proxies, not [Config.HTTPTransport] or API headers.
// The upload URL is a credential; do not log the response that contains it.
func (c *Client) UploadConfig(ctx context.Context, configVersion models.ConfigurationVersionsable, src io.ReaderAt, size int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c == nil || c.configUploadClient == nil {
		return errors.New("upload config: client is uninitialized")
	}
	if src == nil {
		return errors.New("upload config: an archive reader is required")
	}
	if size <= 0 {
		return errors.New("upload config: archive size must be positive")
	}
	target, err := configUploadTarget(configVersion)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, configUploadTimeout)
	defer cancel()
	for attempt := 1; ; attempt++ {
		retry, err := c.putConfig(ctx, target, src, size)
		if !retry || attempt == configUploadAttempts {
			return err
		}
		timer := time.NewTimer(time.Duration(attempt) * 200 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func configUploadTarget(version models.ConfigurationVersionsable) (string, error) {
	missing := errors.New("upload config: configuration version has no upload URL")
	if model, ok := version.(*models.ConfigurationVersions); version == nil || (ok && model == nil) {
		return "", missing
	}
	attrs := version.GetAttributes()
	if model, ok := attrs.(*models.ConfigurationVersions_attributes); attrs == nil || (ok && model == nil) {
		return "", missing
	}
	raw := attrs.GetUploadUrl()
	if raw == nil || *raw == "" {
		return "", missing
	}
	u, err := url.Parse(*raw)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.Hostname() == "" || u.User != nil || strings.Contains(*raw, "#") {
		return "", errors.New("upload config: invalid HTTPS upload URL")
	}
	return *raw, nil
}

func (c *Client) putConfig(ctx context.Context, target string, src io.ReaderAt, size int64) (bool, error) {
	body := &configUploadBody{reader: io.NewSectionReader(src, 0, size), remaining: size}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, body)
	if err != nil {
		return false, errors.New("upload config: cannot create request")
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.configUploadClient.Do(req)
	if err == nil {
		// Limit the drain for connection reuse; never interpret server response data.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, configUploadDrain)) //nolint:errcheck
		_ = resp.Body.Close()                                                    //nolint:errcheck
	}
	readFailed := body.stopReading()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return false, ctxErr
	}
	succeeded := err == nil && resp.StatusCode >= 200 && resp.StatusCode < 300
	if readFailed && (err != nil || succeeded) {
		return false, errors.New("upload config: cannot read archive")
	}
	if err != nil {
		// Do not return or wrap transport errors, which can contain the URL.
		return true, errors.New("upload config: network request failed")
	}
	if succeeded {
		return false, nil
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return false, fmt.Errorf("upload config: redirect refused (HTTP %d)", resp.StatusCode)
	}
	statusErr := fmt.Errorf("upload config: server returned HTTP %d", resp.StatusCode)
	switch resp.StatusCode {
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true, statusErr
	default:
		return false, statusErr
	}
}

// The transport may still be writing a request after Do returns. Closing the
// body waits for any in-flight read and prevents further reads without closing
// the caller's archive.
type configUploadBody struct {
	mu         sync.Mutex
	reader     *io.SectionReader
	remaining  int64
	readFailed bool
}

func (b *configUploadBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reader == nil {
		return 0, io.ErrClosedPipe
	}
	n, err := b.reader.Read(p)
	b.remaining -= int64(n)
	if err == io.EOF && b.remaining > 0 {
		err = io.ErrUnexpectedEOF
	}
	if err != nil && err != io.EOF {
		// Track the failure without relying on or exposing the transport error.
		b.readFailed = true
	}
	return n, err
}

func (b *configUploadBody) Close() error {
	b.stopReading()
	return nil
}

func (b *configUploadBody) stopReading() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reader = nil
	return b.readFailed
}
