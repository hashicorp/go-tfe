# go-tfe v2 examples

Each directory contains a standalone example that can be run from this directory.
Set `TFE_TOKEN` to an API token. `TFE_ADDRESS` is optional and defaults to
`https://app.terraform.io`.

```sh
export TFE_TOKEN=example
export TFE_ADDRESS=https://app.eu.terraform.io
```

## Account details

Get details for the authenticated user:

```sh
go run ./account-details
```

## Account password

Change the authenticated user's password:

```sh
go run ./update-account-password \
  -old-password='current password' \
  -new-password='new password'
```

## Organizations

List organizations, including subscription & default project data:

```sh
go run ./list-with-sideload
```

## Response headers

Get account details and print the response headers:

```sh
go run ./inspect-response-headers
```

## Config upload

Pack the config before creating the configuration version so a packing error
doesn't leave a pending version. In the snippets below, `createVersion` is
your API call to create a configuration version and return its model. Set
`auto-queue-runs` to `false` on creation if you only want to upload.

`PackConfig` writes to an `io.Writer` you provide, so you can choose a temporary
file or an in-memory buffer.

For larger archives, use a temporary file to avoid holding the entire archive
in memory. Choose a `tempDir` outside the config tree. Pass the same file handle
to `UploadConfig` without rewinding.

```go
archive, err := os.CreateTemp(tempDir, "config-*.tar.gz")
if err != nil {
    return err
}
defer os.Remove(archive.Name())
defer archive.Close()

size, err := tfe.PackConfig(ctx, configDir, archive)
if err != nil {
    return err
}
version, err := createVersion(ctx)
if err != nil {
    return err
}
return client.UploadConfig(ctx, version, archive, size)
```

Use a `bytes.Buffer` to keep the archive in memory. To limit its size, wrap the
buffer in an `io.Writer` that rejects writes that would exceed your
compressed-byte limit. `bytes.NewReader` reads the buffer's bytes without
copying them.

```go
var archive bytes.Buffer
size, err := tfe.PackConfig(ctx, configDir, &archive)
if err != nil {
    return err
}
version, err := createVersion(ctx)
if err != nil {
    return err
}
return client.UploadConfig(ctx, version, bytes.NewReader(archive.Bytes()), size)
```
