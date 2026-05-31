// Package planner converts natural language search requests into Directory
// query fields.
//
// The first implementation talks to a local Ollama-compatible model. It is a
// query planner, not a vector index: Directory still performs the authoritative
// search through SearchCIDs.
package planner
