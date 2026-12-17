package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

const (
	embeddingEndpoint = router + "embeddings"
	embeddingModel    = "openai/text-embedding-3-small"
	dimensions        = 512
	embeddingBatch    = 16
)

type themeText struct {
	text    string
	key     [32]byte
	replies []*reply
	vector  []float32
}

func normalizeVector(v []float32, size int) bool {
	if len(v) != size {
		return false
	}
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return false
	}
	norm := math.Sqrt(sum)
	for i, x := range v {
		v[i] = float32(float64(x) / norm)
	}
	return true
}

func readVector(ctx context.Context, db *sql.DB, t *themeText) error {
	var blob []byte
	err := db.QueryRowContext(ctx, "SELECT vector FROM embeddings WHERE hash=?", t.key[:]).Scan(&blob)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	t.vector = decodeVector(blob, dimensions)
	return nil
}

func decodeVector(blob []byte, size int) []float32 {
	if len(blob) != size*4 {
		return nil
	}
	v := make([]float32, size)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(blob[i*4:]))
	}
	if !normalizeVector(v, size) {
		return nil
	}
	return v
}

func encodeVector(v []float32) []byte {
	blob := make([]byte, len(v)*4)
	for j, x := range v {
		binary.LittleEndian.PutUint32(blob[4*j:], math.Float32bits(x))
	}
	return blob
}

func embedBatch(ctx context.Context, db *sql.DB, b *meter, key string, price rate, batch []*themeText) error {
	inputs := make([]string, len(batch))
	for i, t := range batch {
		inputs[i] = t.text
	}
	body := obj{"model": embeddingModel, "input": inputs, "dimensions": dimensions, "encoding_format": "float",
		"provider": obj{"only": []string{price.Provider}, "allow_fallbacks": false,
			"max_price": obj{"prompt": maxTokenPrice / 1000.0, "completion": 0, "request": 0}}}
	vectors, err := requestVectors(ctx, b, key, body, len(batch), dimensions, maxTokenPrice, false)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, v := range vectors {
		blob := encodeVector(v)
		if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO embeddings VALUES(?,?)", batch[i].key[:], blob); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	for i, t := range batch {
		t.vector = vectors[i]
	}
	return nil
}

func collectTexts(t *thread) []*themeText {
	unique := map[string]*themeText{}
	var texts []*themeText
	authors := map[string]bool{}
	for i := range t.Replies {
		r := &t.Replies[i]
		text := strings.Join(strings.Fields(r.Post.Record.Text), " ")
		if text == "" || len(text) > 8192 {
			continue
		}
		authors[r.Post.Author.DID] = true
		item := unique[text]
		if item == nil {
			item = &themeText{text: text, key: sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%s", embeddingModel, dimensions, text)))}
			unique[text] = item
			texts = append(texts, item)
		}
		item.replies = append(item.replies, r)
	}
	if len(authors) < 3 || len(texts) < 2 {
		return nil
	}
	return texts
}

func requestVectors(ctx context.Context, b *meter, key string, body obj, count, size int, ceiling int64, image bool) ([][]float32, error) {
	var res struct {
		Model string
		Data  []struct {
			Index     *int
			Embedding []float32
		}
		Usage struct {
			Cost   json.Number
			Tokens int64 `json:"prompt_tokens"`
		}
	}
	b.mu.Lock()
	ticket, err := b.reserveLocked(ctx, image, reservation{max: int64(count) * 8192 * ceiling})
	b.mu.Unlock()
	if err != nil {
		return nil, err
	}
	err = request(ctx, embeddingEndpoint, key, body, &res)
	// Some embedding responses only report input tokens. Use the price ceiling.
	cost := res.Usage.Cost
	if cost == "" && err == nil && res.Usage.Tokens > 0 && res.Usage.Tokens <= ticket.max/ceiling {
		cost = json.Number(fmt.Sprintf("0.%09d", res.Usage.Tokens*ceiling))
	}
	if billErr := b.settle(ticket, cost); billErr != nil {
		return nil, billErr
	}
	if err != nil {
		return nil, err
	}
	// OpenRouter can return the provider's short model ID.
	model := body["model"].(string)
	_, short, _ := strings.Cut(model, "/")
	if (res.Model != model && res.Model != short) || len(res.Data) != count {
		return nil, fmt.Errorf("incomplete embeddings")
	}
	vectors := make([][]float32, count)
	for _, d := range res.Data {
		if d.Index == nil || *d.Index < 0 || *d.Index >= count || vectors[*d.Index] != nil || !normalizeVector(d.Embedding, size) {
			return nil, fmt.Errorf("invalid embedding")
		}
		vectors[*d.Index] = d.Embedding
	}

	return vectors, nil
}

func cosine(a, b []float32) float32 {
	var score float32
	for i, x := range a {
		score += x * b[i]
	}
	return score
}
