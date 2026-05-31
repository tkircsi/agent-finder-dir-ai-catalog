// Package server contains the HTTP API for the Agent Finder facade.
//
// GET /agents is for browsing and returns a root AI Catalog with nested
// per-source catalogs. POST /search is for intent-based lookup and returns a
// flat list of matching entries.
package server
