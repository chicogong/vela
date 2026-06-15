package search

// This file defines the Strategy types for Vela's pluggable search pipeline.
//
// The Engine delegates retrieval to Strategy implementations.
// Each Strategy fetches candidates from the Adapter independently.
// The Engine then fuses results with RRF.
//
// Built-in strategies:
//   - BM25Strategy: keyword-based sparse retrieval
//   - KNNStrategy:  dense vector retrieval
//
// Custom strategies can be added by implementing the Strategy interface.
