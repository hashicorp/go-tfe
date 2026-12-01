// Copyright IBM Corp. 2018, 2026
// SPDX-License-Identifier: MPL-2.0

package tfe

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

type configArchiveEntry struct {
	kind byte
	body string
	link string
}

func readConfigArchive(t *testing.T, archive io.Reader) map[string]configArchiveEntry {
	t.Helper()
	gz, err := gzip.NewReader(archive)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, gz.Close()) })
	reader := tar.NewReader(gz)
	entries := make(map[string]configArchiveEntry)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		body, err := io.ReadAll(reader)
		require.NoError(t, err)
		entries[header.Name] = configArchiveEntry{kind: header.Typeflag, body: string(body), link: header.Linkname}
	}
	return entries
}

func TestPackConfigIgnore(t *testing.T) {
	dir := t.TempDir()
	writeConfigFixture(t, dir, "main.tf", "test config")
	writeConfigFixture(t, dir, ".terraformignore", "ignored.tf\n")
	writeConfigFixture(t, dir, "ignored.tf", "ignored")
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), 0o700))
	writeConfigFixture(t, dir, ".git/config", "default exclusion")

	entries := readConfigArchive(t, bytes.NewReader(packConfigBytes(t, dir)))
	require.Equal(t, configArchiveEntry{kind: tar.TypeReg, body: "test config"}, entries["main.tf"])
	require.NotContains(t, entries, "ignored.tf")
	require.NotContains(t, entries, ".git/config")

	entries = readConfigArchive(t, bytes.NewReader(packConfigBytes(t, dir, WithTerraformIgnore(false))))
	require.Contains(t, entries, "ignored.tf")
	require.Contains(t, entries, ".git/config")
}

func TestPackConfigSymlinks(t *testing.T) {
	repo := t.TempDir()
	dir := filepath.Join(repo, "config")
	require.NoError(t, os.Mkdir(dir, 0o700))
	writeConfigFixture(t, repo, "shared.tf", "shared contents")
	writeConfigFixture(t, dir, "main.tf", "config contents")
	makeConfigSymlink(t, "main.tf", filepath.Join(dir, "local.tf"))
	makeConfigSymlink(t, "../shared.tf", filepath.Join(dir, "external.tf"))
	makeConfigSymlink(t, "config", filepath.Join(repo, "current"))

	size, err := PackConfig(t.Context(), dir, io.Discard)
	require.Error(t, err)
	require.Zero(t, size)

	entries := readConfigArchive(t, bytes.NewReader(packConfigBytes(t, dir, WithExternalSymlinkDereference())))
	require.Equal(t, configArchiveEntry{kind: tar.TypeSymlink, link: "main.tf"}, entries["local.tf"])
	require.Equal(t, configArchiveEntry{kind: tar.TypeReg, body: "shared contents"}, entries["external.tf"])
	target, err := os.Readlink(filepath.Join(dir, "external.tf"))
	require.NoError(t, err)
	require.Equal(t, "../shared.tf", filepath.ToSlash(target))

	size, err = PackConfig(t.Context(), filepath.Join(repo, "current")+string(os.PathSeparator), io.Discard, WithExternalSymlinkDereference())
	require.ErrorContains(t, err, "symbolic link")
	require.Zero(t, size)
}

func TestPackConfigValidation(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var dst bytes.Buffer
	size, err := PackConfig(ctx, dir, &dst)
	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, size)
	require.Zero(t, dst.Len())

	size, err = PackConfig(t.Context(), "", &dst)
	require.ErrorContains(t, err, "config directory is required")
	require.Zero(t, size)
	require.Zero(t, dst.Len())

	size, err = PackConfig(t.Context(), dir, nil)
	require.ErrorContains(t, err, "archive writer is required")
	require.Zero(t, size)

	require.Empty(t, readConfigArchive(t, bytes.NewReader(packConfigBytes(t, dir))))
}

func TestPackConfigWriterErrors(t *testing.T) {
	cause := errors.New("test write failure")
	for _, test := range []struct {
		name string
		dst  io.Writer
		want error
	}{
		{"write failure", configWriterFunc(func([]byte) (int, error) { return 0, cause }), cause},
		{"short write", configWriterFunc(func(p []byte) (int, error) { return len(p) - 1, nil }), io.ErrShortWrite},
	} {
		t.Run(test.name, func(t *testing.T) {
			size, err := PackConfig(t.Context(), t.TempDir(), test.dst)
			require.ErrorIs(t, err, test.want)
			require.Zero(t, size)
		})
	}
}

func TestPackConfigConcurrentIgnore(t *testing.T) {
	withRules, withDefaults := t.TempDir(), t.TempDir()
	writeConfigFixture(t, withRules, ".terraformignore", "!main.tf\n")
	writeConfigFixture(t, withRules, "main.tf", "test config")
	writeConfigFixture(t, withDefaults, "main.tf", "test config")
	start := make(chan struct{})
	var workers sync.WaitGroup
	for _, dir := range []string{withRules, withDefaults} {
		workers.Go(func() {
			<-start
			_, err := PackConfig(t.Context(), dir, io.Discard)
			if err != nil {
				t.Error(err)
			}
		})
	}
	close(start)
	workers.Wait()
}

func packConfigBytes(t *testing.T, dir string, opts ...PackConfigOption) []byte {
	t.Helper()
	var dst bytes.Buffer
	size, err := PackConfig(t.Context(), dir, &dst, opts...)
	require.NoError(t, err)
	require.Equal(t, int64(dst.Len()), size)
	require.Positive(t, size)
	return dst.Bytes()
}

type configWriterFunc func([]byte) (int, error)

func (f configWriterFunc) Write(p []byte) (int, error) { return f(p) }

func writeConfigFixture(t *testing.T, dir, name, contents string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o600))
}

func makeConfigSymlink(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(filepath.FromSlash(target), link)
	if os.IsPermission(err) {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	require.NoError(t, err)
}
