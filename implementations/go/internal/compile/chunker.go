package compile

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/chicogong/vela/internal/embedding"
)

// Chunker splits a document into one or more chunk documents.
// If no chunking is needed (e.g. the document is short enough), the
// implementation returns a single-element slice containing the original doc.
type Chunker interface {
	// Chunk splits doc into one or more derived documents.
	// Each chunk inherits Source and Metadata from the parent, and adds
	// _chunk_strategy, _parent_id, _chunk_index, and _chunk_offset metadata.
	Chunk(doc Document) []Document
}

// NewChunker returns the appropriate Chunker based on strategy and parameters.
//   - "fixed" (default): fixed-size window with optional overlap
//   - "sentence": splits at sentence boundaries, respecting ChunkSize upper limit
//   - "semantic": uses embedding similarity to detect semantic boundaries
func NewChunker(strategy string, chunkSize, chunkOverlap int, embedder embedding.Embedder) Chunker {
	switch strategy {
	case "sentence":
		return &SentenceChunker{Size: chunkSize, Overlap: chunkOverlap}
	case "semantic":
		return &SemanticChunker{
			Size:      chunkSize,
			Overlap:   chunkOverlap,
			Embedder:  embedder,
			WindowSize: 64,       // small window for similarity comparison
			Threshold:  -0.3,     // split when similarity drop exceeds this (negative = more splits)
			MinChunkSize: 128,    // minimum chunk size in chars
		}
	default: // "fixed"
		return &FixedSizeChunker{Size: chunkSize, Overlap: chunkOverlap}
	}
}

// --- FixedSizeChunker ---

// FixedSizeChunker splits documents into fixed-size overlapping windows.
// This is the classic sliding-window approach: each chunk has exactly ChunkSize
// characters (except the last), and consecutive chunks overlap by Overlap chars.
// All measurements are in Unicode characters (runes), not bytes — safe for CJK.
type FixedSizeChunker struct {
	Size    int // max chunk size in characters (0 = no chunking)
	Overlap int // overlap between consecutive chunks
}

func (c *FixedSizeChunker) Chunk(doc Document) []Document {
	if c.Size <= 0 {
		return []Document{doc}
	}
	return chunkFixedSize(doc, c.Size, c.Overlap)
}

// chunkFixedSize is the original fixed-size chunking algorithm, extracted from
// the old chunkDocument function.
func chunkFixedSize(doc Document, chunkSize, overlap int) []Document {
	runes := []rune(doc.Content)
	if len(runes) <= chunkSize {
		return []Document{doc}
	}

	step := chunkSize - overlap
	if step <= 0 {
		step = 1
	}

	var chunks []Document
	chunkIndex := 0
	for start := 0; start < len(runes); start += step {
		end := start + chunkSize
		if end > len(runes) {
			end = len(runes)
		}

		chunkIndex++
		chunk := Document{
			ID:      fmt.Sprintf("%s-chunk-%03d", doc.ID, chunkIndex),
			Content: string(runes[start:end]),
			Source:  doc.Source,
			Metadata: copyMetadata(doc.Metadata, map[string]string{
				"_parent_id":     doc.ID,
				"_chunk_index":   fmt.Sprintf("%d", chunkIndex),
				"_chunk_strategy": "fixed",
				"_chunk_size":    fmt.Sprintf("%d", chunkSize),
				"_chunk_offset":  fmt.Sprintf("%d", start),
			}),
		}
		chunks = append(chunks, chunk)

		if end >= len(runes) {
			break
		}
	}

	return chunks
}

// --- SentenceChunker ---

// SentenceChunker splits documents at sentence boundaries.
// It first segments the text into sentences (supporting CJK and Western
// punctuation), then greedily packs sentences into chunks that respect the
// Size limit. If a single sentence exceeds Size, it falls back to fixed-size
// splitting for that sentence. Overlap is achieved by prepending the last
// N characters of the previous chunk.
type SentenceChunker struct {
	Size    int // max chunk size in characters
	Overlap int // overlap between consecutive chunks
}

// sentenceEndings matches sentence-ending punctuation.
// Two patterns:
// 1. CJK punctuation (。！？) — no whitespace required after (CJK doesn't use spaces)
// 2. Western punctuation (.!?) — followed by whitespace or end-of-string
var sentenceEndings = regexp.MustCompile(`[。！？]+|[\.!\?]+(?:\s+|$)`)

// splitSentences segments text into sentences using punctuation boundaries.
// Supports both CJK (。！？) and Western (.!?) sentence endings.
func splitSentences(text string) []string {
	if text == "" {
		return nil
	}

	// Find all sentence boundary positions
	indices := sentenceEndings.FindAllStringIndex(text, -1)

	if len(indices) == 0 {
		// No sentence boundaries found — return the whole text as one sentence
		return []string{text}
	}

	var sentences []string
	start := 0
	for _, match := range indices {
		// match[1] is the end of the full match (includes trailing whitespace for Western)
		end := match[1]
		sentence := strings.TrimSpace(text[start:end])
		if sentence != "" {
			sentences = append(sentences, sentence)
		}
		start = end
	}

	// Trailing text after last punctuation
	if start < len(text) {
		trailing := strings.TrimSpace(text[start:])
		if trailing != "" {
			sentences = append(sentences, trailing)
		}
	}

	return sentences
}

func (c *SentenceChunker) Chunk(doc Document) []Document {
	if c.Size <= 0 {
		return []Document{doc}
	}

	runes := []rune(doc.Content)
	if len(runes) <= c.Size {
		return []Document{doc}
	}

	sentences := splitSentences(doc.Content)
	if len(sentences) == 0 {
		return []Document{doc}
	}

	var chunks []Document
	var currentBuf strings.Builder
	chunkIndex := 0
	offset := 0 // rune offset into original content
	lastChunkTail := "" // for overlap

	for _, sent := range sentences {
		sentRunes := []rune(sent)

		// If a single sentence exceeds Size, split it with fixed-size
		if len(sentRunes) > c.Size {
			// Flush current buffer first
			if currentBuf.Len() > 0 {
				chunkIndex++
				content := currentBuf.String()
				chunks = append(chunks, makeChunk(doc, chunkIndex, content, offset, "sentence"))
				lastChunkTail = tailRunes(content, c.Overlap)
				currentBuf.Reset()
				offset += len([]rune(content))
			}
			// Fixed-size split the oversized sentence
			fixedChunks := chunkFixedSize(Document{
				ID:       doc.ID,
				Content:  sent,
				Source:   doc.Source,
				Metadata: doc.Metadata,
			}, c.Size, c.Overlap)
			for _, fc := range fixedChunks {
				chunkIndex++
				// Override strategy metadata
				fc.Metadata["_chunk_strategy"] = "sentence"
				fc.Metadata["_parent_id"] = doc.ID
				chunks = append(chunks, fc)
			}
			offset += len(sentRunes)
			continue
		}

		// Would adding this sentence exceed the size limit?
		testLen := currentBuf.Len() + len(sent) + 1 // +1 for space separator
		if currentBuf.Len() > 0 && testLen > c.Size {
			// Flush current buffer as a chunk
			chunkIndex++
			content := currentBuf.String()
			chunks = append(chunks, makeChunk(doc, chunkIndex, content, offset, "sentence"))
			lastChunkTail = tailRunes(content, c.Overlap)
			// Start new buffer with overlap from previous chunk
			currentBuf.Reset()
			if c.Overlap > 0 && lastChunkTail != "" {
				currentBuf.WriteString(lastChunkTail)
			}
			offset += len([]rune(content)) - len([]rune(lastChunkTail))
		}

		// Add sentence to current buffer
		if currentBuf.Len() > 0 {
			currentBuf.WriteString(" ")
		}
		currentBuf.WriteString(sent)
	}

	// Flush remaining buffer
	if currentBuf.Len() > 0 {
		chunkIndex++
		content := currentBuf.String()
		chunks = append(chunks, makeChunk(doc, chunkIndex, content, offset, "sentence"))
	}

	return chunks
}

// --- SemanticChunker ---

// SemanticChunker splits documents at semantic boundaries detected by
// embedding similarity. It works in three phases:
//  1. Split the document into small overlapping windows and embed each.
//  2. Compute cosine similarity between adjacent windows; identify "valleys"
//     (places where similarity drops significantly).
//  3. Split at the deepest valleys, respecting Size and MinChunkSize constraints.
//
// If no Embedder is configured, it falls back to SentenceChunker.
type SemanticChunker struct {
	Size       int                 // max chunk size in characters
	Overlap    int                 // overlap between consecutive chunks
	Embedder   embedding.Embedder  // embedding model for boundary detection
	WindowSize int                 // small window size for similarity comparison (default: 64)
	Threshold  float64             // similarity drop threshold (default: -0.3, negative = more splits)
	MinChunkSize int              // minimum chunk size in characters (default: 128)
}

func (c *SemanticChunker) Chunk(doc Document) []Document {
	if c.Size <= 0 {
		return []Document{doc}
	}

	runes := []rune(doc.Content)
	if len(runes) <= c.Size {
		return []Document{doc}
	}

	// Fall back to sentence chunking if no embedder
	if c.Embedder == nil {
		sc := &SentenceChunker{Size: c.Size, Overlap: c.Overlap}
		chunks := sc.Chunk(doc)
		for i := range chunks {
			chunks[i].Metadata["_chunk_strategy"] = "semantic"
		}
		return chunks
	}

	// Phase 1: Create small windows and embed them
	windowSize := c.WindowSize
	if windowSize <= 0 {
		windowSize = 64
	}
	minChunk := c.MinChunkSize
	if minChunk <= 0 {
		minChunk = 128
	}

	var windows []string
	step := windowSize / 2 // 50% overlap between windows
	if step <= 0 {
		step = windowSize
	}
	for start := 0; start < len(runes); start += step {
		end := start + windowSize
		if end > len(runes) {
			end = len(runes)
		}
		windows = append(windows, string(runes[start:end]))
		if end >= len(runes) {
			break
		}
	}

	// Embed all windows
	vecs, err := c.Embedder.EmbedBatch(context.Background(), windows)
	if err != nil || len(vecs) < 2 {
		// Fallback to sentence chunking on embedding failure
		sc := &SentenceChunker{Size: c.Size, Overlap: c.Overlap}
		chunks := sc.Chunk(doc)
		for i := range chunks {
			chunks[i].Metadata["_chunk_strategy"] = "semantic"
		}
		return chunks
	}

	// Phase 2: Compute cosine similarity between adjacent windows
	similarities := make([]float64, len(vecs)-1)
	for i := 0; i < len(vecs)-1; i++ {
		similarities[i] = cosineSim(vecs[i], vecs[i+1])
	}

	// Phase 3: Find split points at similarity valleys
	splitPoints := c.findSplitPoints(similarities, len(runes), step, minChunk)

	// If no good split points found, fall back to fixed-size
	if len(splitPoints) == 0 {
		chunks := chunkFixedSize(doc, c.Size, c.Overlap)
		for i := range chunks {
			chunks[i].Metadata["_chunk_strategy"] = "semantic"
		}
		return chunks
	}

	// Create chunks from split points
	var chunks []Document
	chunkIndex := 0
	prevSplit := 0

	for _, sp := range splitPoints {
		chunkIndex++
		content := string(runes[prevSplit:sp])
		chunk := Document{
			ID:      fmt.Sprintf("%s-chunk-%03d", doc.ID, chunkIndex),
			Content: content,
			Source:  doc.Source,
			Metadata: copyMetadata(doc.Metadata, map[string]string{
				"_parent_id":      doc.ID,
				"_chunk_index":    fmt.Sprintf("%d", chunkIndex),
				"_chunk_strategy": "semantic",
				"_chunk_offset":   fmt.Sprintf("%d", prevSplit),
			}),
		}
		chunks = append(chunks, chunk)
		prevSplit = sp
	}

	// Last chunk (from last split to end)
	if prevSplit < len(runes) {
		chunkIndex++
		content := string(runes[prevSplit:])
		chunk := Document{
			ID:      fmt.Sprintf("%s-chunk-%03d", doc.ID, chunkIndex),
			Content: content,
			Source:  doc.Source,
			Metadata: copyMetadata(doc.Metadata, map[string]string{
				"_parent_id":      doc.ID,
				"_chunk_index":    fmt.Sprintf("%d", chunkIndex),
				"_chunk_strategy": "semantic",
				"_chunk_offset":   fmt.Sprintf("%d", prevSplit),
			}),
		}
		chunks = append(chunks, chunk)
	}

	return chunks
}

// findSplitPoints identifies the best split points based on similarity valleys.
func (c *SemanticChunker) findSplitPoints(similarities []float64, totalRunes, windowStep, minChunk int) []int {
	if len(similarities) == 0 {
		return nil
	}

	// Compute average similarity
	var sum float64
	for _, s := range similarities {
		sum += s
	}
	avgSim := sum / float64(len(similarities))

	// Find points where similarity drops below threshold relative to average
	type valley struct {
		index int    // index in similarities array
		score float64 // how much below average
	}
	var valleys []valley
	for i, sim := range similarities {
		drop := sim - avgSim
		if drop < c.Threshold {
			valleys = append(valleys, valley{index: i, score: drop})
		}
	}

	// Sort valleys by score (most negative = deepest valley = best split point)
	// We want the deepest valleys first
	for i := 0; i < len(valleys); i++ {
		for j := i + 1; j < len(valleys); j++ {
			if valleys[j].score < valleys[i].score {
				valleys[i], valleys[j] = valleys[j], valleys[i]
			}
		}
	}

	// Convert valley indices to rune offsets and select split points
	// that respect minChunkSize and maxSize constraints
	var splits []int
	splits = append(splits, 0) // start boundary

	for _, v := range valleys {
		runeOffset := (v.index + 1) * windowStep
		if runeOffset > totalRunes {
			runeOffset = totalRunes
		}

		lastSplit := splits[len(splits)-1]
		chunkLen := runeOffset - lastSplit
		remainingLen := totalRunes - runeOffset

		// Ensure minimum chunk size and that remaining text is also big enough
		if chunkLen >= minChunk && remainingLen >= minChunk/2 {
			splits = append(splits, runeOffset)
		}
	}

	// Remove the start boundary (0), we only need the split points
	if len(splits) > 0 && splits[0] == 0 {
		splits = splits[1:]
	}

	return splits
}

// --- Helpers ---

// makeChunk creates a chunk document with standard metadata.
func makeChunk(doc Document, chunkIndex int, content string, offset int, strategy string) Document {
	return Document{
		ID:      fmt.Sprintf("%s-chunk-%03d", doc.ID, chunkIndex),
		Content: content,
		Source:  doc.Source,
		Metadata: copyMetadata(doc.Metadata, map[string]string{
			"_parent_id":      doc.ID,
			"_chunk_index":    fmt.Sprintf("%d", chunkIndex),
			"_chunk_strategy": strategy,
			"_chunk_size":     fmt.Sprintf("%d", len([]rune(content))),
			"_chunk_offset":   fmt.Sprintf("%d", offset),
		}),
	}
}

// tailRunes returns the last n runes of s as a string.
func tailRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[len(runes)-n:])
}

// cosineSim computes cosine similarity between two vectors.
func cosineSim(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

// isSentenceBreak returns true if the rune is a sentence-ending punctuation.
func isSentenceBreak(r rune) bool {
	return r == '.' || r == '!' || r == '?' || r == '。' || r == '！' || r == '？'
}
