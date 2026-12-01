# Unreleased

* Enhancement: Add `PackConfig` and `Client.UploadConfig` to package a Terraform config directory into caller-provided storage and upload it to a configuration version.

# v2.16.0

* Enhancement: The latest API operations are available.

# v2.15.0

* IMPORTANT ENHANCEMENT: `tfe.APIError` `Error()` has been modified to return joined error details from the response body instead of a description of the HTTP status when the response has an HTTP status of 400 or higher. For example, APIError Error() strings are now in the form `Unprocessable Content: 'name' is required` instead of `422 Unprocessable Content`
* Enhancement: The latest API operations are available.

# v2.14.0

* Enhancement: The latest API operations are available.

# v2.13.0

* Bug Fix: GET responses now properly assign included property schemas when used in conjunction with include request parameters.
* Enhancement: Most available `include` query parameters are now enumerated in applicable GET requests.
* Enhancement: FindSideloadedResource function simplifies finding a sideloaded resource using an ID from the relationships of another resource. See [README.md](README.md) for details.

# v2.12.0

* Enhancement: The latest API operations are available.

# v2.11.0

* Bug Fix: Some pagingation parameter types in get responses were incorrectly shaped and, as a result, returned null.
* Bug Fix: PolicySetUpdateOptions: TagSelectorMatchingLogic type has been changed to NullableString to make it possible to clear that field.
* Enhancement: Add support for stack-level notification configurations.
* Enhancement: The latest API operations are available.

# v2.10.0

* Enhancement: The latest API operations are available.

# v2.9.0

* Enhancement: The latest API operations are available.

# v2.8.0

* Enhancement: The latest API operations are available.

# v2.7.0

* Enhancement: The latest API operations are available.

# v2.6.0

* Enhancement: The latest API operations are available.

# v2.5.0

* Enhancement: The latest API operations are available.

* Bug Fix: Set `Content-Type: application/vnd.api+json` on POST, PATCH, and DELETE requests without a body.

* Enhancement: NewClient configuration now supports `HTTPTransport` option, allowing you to customize many more aspects of every request round trip. 
* Enhancement: Workspace reads in the v2 client now include No-Code metadata: nullable
  `source-module-id` and `no-code-upgrade-available` attributes, plus a `no-code-module-version`
  relationship to a typed `no-code-module-versions` resource (`module-version`, `version-number`).
  These fields are omitted or null when the workspace is not No-Code. Prefer the relationship over
  `source-module-id` for a typed link to the current module version.
  
# v2.4.0

* Enhancement: The latest API operations are available.

# v2.3.0

* Enhancement: The latest API operations are available.

# v2.2.0

* Enhancement: The latest API operations are available.

# v2.1.0

* Enhancement: The latest API operations are available.

# v2.0.0

The go-tfe v2 package has been added to this repository and contains substantial breaking changes
and improvements to the v1 package.

See [docs/UPGRADING.md](docs/UPGRADING.md) for more details.
