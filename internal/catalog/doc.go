// Package catalog contains the small subset of AI Catalog data structures that
// this PoC needs to produce responses.
//
// The structs intentionally model the logical JSON shape used by AI Catalog,
// not Directory or OCI internals. Native artifacts remain opaque and are carried
// through Entry.URL or Entry.Data.
package catalog
