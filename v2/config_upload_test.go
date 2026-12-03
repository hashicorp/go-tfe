// Copyright IBM Corp. 2018, 2026
// SPDX-License-Identifier: MPL-2.0

package tfe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hashicorp/go-tfe/v2/api/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUploadConfigReplayAndIsolation(t *testing.T) {
	t.Run("buffer", func(t *testing.T) {
		data := packConfigBytes(t, testConfigDir(t))
		assertConfigUploadReplay(t, bytes.NewReader(data), data)
	})
	t.Run("file", func(t *testing.T) {
		file, err := os.CreateTemp(t.TempDir(), "config-*.tar.gz")
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, file.Close()) })
		size, err := PackConfig(t.Context(), testConfigDir(t), file)
		require.NoError(t, err)
		require.Positive(t, size)
		info, err := file.Stat()
		require.NoError(t, err)
		require.Equal(t, info.Size(), size)
		data, err := io.ReadAll(io.NewSectionReader(file, 0, size))
		require.NoError(t, err)
		require.Equal(t, "test config", readConfigArchive(t, bytes.NewReader(data))["main.tf"].body)

		// Bytes past the requested range must not be sent on either attempt.
		n, err := file.WriteString("outside the archive")
		require.NoError(t, err)
		assertConfigUploadReplay(t, file, data)
		pos, err := file.Seek(0, io.SeekCurrent)
		require.NoError(t, err, "upload must leave the file open")
		require.Equal(t, size+int64(n), pos, "upload must not move the file position")
	})
}

func assertConfigUploadReplay(t *testing.T, src io.ReaderAt, data []byte) {
	t.Helper()
	var requests atomic.Int32
	const targetPath = "/outside-api/a%2Fb?sig=dummy%2Bvalue&part=one&part=two"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPut, r.Method)
		assert.Equal(t, targetPath, r.RequestURI)
		assert.Equal(t, "application/octet-stream", r.Header.Get("Content-Type"))
		assert.Equal(t, int64(len(data)), r.ContentLength)
		assert.Empty(t, r.TransferEncoding)
		for _, header := range []string{"Authorization", "Cookie", "X-API-Private"} {
			assert.Empty(t, r.Header.Values(header))
		}
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, data, body)
		if requests.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	var apiCalls, apiRetries atomic.Int32
	client, err := NewClient(&Config{
		Address: srv.URL,
		Token:   "api-private-token",
		Headers: http.Header{"Cookie": {"session=private"}, "X-Api-Private": {"private"}},
		HTTPTransport: configRoundTripper(func(*http.Request) (*http.Response, error) {
			apiCalls.Add(1)
			return nil, errors.New("unexpected API request")
		}),
		RetryServerErrors: true,
		RetryHook:         func(int, *http.Response) { apiRetries.Add(1) },
	})
	require.NoError(t, err)
	useLocalUploadTLS(client, srv)
	require.NoError(t, client.UploadConfig(t.Context(), configUploadVersion(srv.URL+targetPath), src, int64(len(data))))
	require.EqualValues(t, 2, requests.Load())
	require.Zero(t, apiCalls.Load())
	require.Zero(t, apiRetries.Load())
}

func TestUploadConfigResponses(t *testing.T) {
	for _, test := range []struct {
		status   int
		attempts int32
		want     string
	}{
		{http.StatusTemporaryRedirect, 1, "redirect refused"},
		{http.StatusForbidden, 1, "HTTP 403"},
		{http.StatusBadGateway, 3, "HTTP 502"},
	} {
		t.Run(test.want, func(t *testing.T) {
			const secret = "dummy-capability-secret"
			var attempts, redirected atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/redirect" {
					redirected.Add(1)
					w.WriteHeader(http.StatusNoContent)
					return
				}
				attempts.Add(1)
				w.Header().Set("Location", "/redirect?sig="+secret)
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, secret)
			}))
			t.Cleanup(srv.Close)
			client := newTestConfigClient(t)
			useLocalUploadTLS(client, srv)
			src := bytes.NewReader(packConfigBytes(t, testConfigDir(t)))
			err := client.UploadConfig(t.Context(), configUploadVersion(srv.URL+"/object?sig="+secret), src, src.Size())
			require.ErrorContains(t, err, test.want)
			require.NotContains(t, err.Error(), secret)
			require.Equal(t, test.attempts, attempts.Load())
			require.Zero(t, redirected.Load())
		})
	}
}

func TestUploadConfigValidation(t *testing.T) {
	client := newTestConfigClient(t)
	var requests atomic.Int32
	client.configUploadClient = &http.Client{Transport: configRoundTripper(func(*http.Request) (*http.Response, error) {
		requests.Add(1)
		return nil, errors.New("unexpected request")
	})}
	src := bytes.NewReader(packConfigBytes(t, testConfigDir(t)))
	const secret = "dummy-capability-secret"
	for _, target := range []string{
		"/object?sig=" + secret,
		"http://example.test/" + secret,
		"https://" + secret + "@example.test/object",
		"https://example.test/object#" + secret,
		"https://example.test/%zz?sig=" + secret,
		"https://:443/object?sig=" + secret,
	} {
		err := client.UploadConfig(t.Context(), configUploadVersion(target), src, src.Size())
		require.ErrorContains(t, err, "invalid HTTPS upload URL")
		require.NotContains(t, err.Error(), secret)
	}
	var nilVersion *models.ConfigurationVersions
	var nilAttributes *models.ConfigurationVersions_attributes
	versionWithoutAttributes := models.NewConfigurationVersions()
	versionWithoutAttributes.SetAttributes(nilAttributes)
	for _, version := range []models.ConfigurationVersionsable{nil, nilVersion, versionWithoutAttributes, configUploadVersion("")} {
		require.ErrorContains(t, client.UploadConfig(t.Context(), version, src, src.Size()), "has no upload URL")
	}
	target := configUploadVersion("https://example.test/object")
	require.ErrorContains(t, client.UploadConfig(t.Context(), target, nil, src.Size()), "archive reader is required")
	for _, size := range []int64{0, -1} {
		require.ErrorContains(t, client.UploadConfig(t.Context(), target, src, size), "archive size must be positive")
	}
	require.Zero(t, requests.Load())
}

func TestUploadConfigTransportErrorAndCancellation(t *testing.T) {
	t.Run("transport errors are sanitized", func(t *testing.T) {
		const secret = "dummy-capability-secret"
		client := newTestConfigClient(t)
		client.configUploadClient = &http.Client{Transport: configRoundTripper(func(r *http.Request) (*http.Response, error) {
			return nil, errors.New(r.URL.String())
		})}
		src := bytes.NewReader(packConfigBytes(t, testConfigDir(t)))
		err := client.UploadConfig(t.Context(), configUploadVersion("https://example.test/object?sig="+secret), src, src.Size())
		require.ErrorContains(t, err, "network request failed")
		require.NotContains(t, err.Error(), secret)
	})
	t.Run("deadline interrupts backoff", func(t *testing.T) {
		src := bytes.NewReader(packConfigBytes(t, testConfigDir(t)))
		synctest.Test(t, func(t *testing.T) {
			client := newTestConfigClient(t)
			attempts := 0
			client.configUploadClient = &http.Client{Transport: configRoundTripper(func(*http.Request) (*http.Response, error) {
				attempts++
				return nil, errors.New("retryable")
			})}
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			err := client.UploadConfig(ctx, configUploadVersion("https://example.test/object"), src, src.Size())
			require.ErrorIs(t, err, context.DeadlineExceeded)
			require.Equal(t, 1, attempts)
		})
	})
}

func TestUploadConfigArchiveReadError(t *testing.T) {
	const privateDetail = "dummy-private-detail"
	for _, test := range []struct {
		name string
		src  io.ReaderAt
	}{
		{"short source", bytes.NewReader([]byte("short"))},
		{"read failure", configReaderAtFunc(func([]byte, int64) (int, error) {
			return 0, errors.New(privateDetail)
		})},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := newTestConfigClient(t)
			attempts := 0
			client.configUploadClient = &http.Client{Transport: configRoundTripper(func(req *http.Request) (*http.Response, error) {
				attempts++
				defer req.Body.Close()
				_, err := io.Copy(io.Discard, req.Body)
				return nil, err
			})}
			version := configUploadVersion("https://example.test/object?sig=" + privateDetail)
			err := client.UploadConfig(t.Context(), version, test.src, 10)
			require.EqualError(t, err, "upload config: cannot read archive")
			require.Equal(t, 1, attempts)
		})
	}
}

func TestUploadConfigStopsReadingOnReturn(t *testing.T) {
	client := newTestConfigClient(t)
	var requestBody io.ReadCloser
	client.configUploadClient = &http.Client{Transport: configRoundTripper(func(req *http.Request) (*http.Response, error) {
		// Simulate a transport that returns a response before closing the body.
		requestBody = req.Body
		return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
	})}
	src := bytes.NewReader(packConfigBytes(t, testConfigDir(t)))
	require.NoError(t, client.UploadConfig(t.Context(), configUploadVersion("https://example.test/object"), src, src.Size()))
	_, err := requestBody.Read(make([]byte, 1))
	require.ErrorIs(t, err, io.ErrClosedPipe)
	require.NoError(t, requestBody.Close())
}

func useLocalUploadTLS(client *Client, server *httptest.Server) {
	client.configUploadClient = &http.Client{
		Transport:     server.Client().Transport,
		CheckRedirect: defaultConfigUploadClient.CheckRedirect,
	}
}

func newTestConfigClient(t *testing.T) *Client {
	t.Helper()
	client, err := NewClient(&Config{Token: "not-a-real-token"})
	require.NoError(t, err)
	return client
}

func testConfigDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeConfigFixture(t, dir, "main.tf", "test config")
	return dir
}

func configUploadVersion(target string) *models.ConfigurationVersions {
	version := models.NewConfigurationVersions()
	attrs := models.NewConfigurationVersions_attributes()
	attrs.SetUploadUrl(&target)
	version.SetAttributes(attrs)
	return version
}

type configReaderAtFunc func([]byte, int64) (int, error)

func (f configReaderAtFunc) ReadAt(p []byte, off int64) (int, error) {
	return f(p, off)
}

type configRoundTripper func(*http.Request) (*http.Response, error)

func (f configRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
