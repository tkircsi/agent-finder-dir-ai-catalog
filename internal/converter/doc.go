// Package converter turns Directory records into AI Catalog entries.
//
// Converters are pluggable because the PoC starts with OASF records, but a
// future Directory-backed Agent Finder may need to expose other media-typed
// objects directly. A converter may return more than one entry because a single
// Directory record can represent a multi-artifact bundle.
package converter
