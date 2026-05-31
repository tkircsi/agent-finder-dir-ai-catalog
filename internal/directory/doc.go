// Package directory wraps the Directory Go client behind the source abstraction
// used by the HTTP layer.
//
// A Source represents one Directory API endpoint. A MultiSource fans out the
// same query to several sources, such as a local insecure daemon and a remote
// OIDC-protected production node. The package deliberately searches CIDs first
// and only then uses batch pull/lookup operations, so semantic search does not
// require prefetching all Directory records.
package directory
