package embedding

// Embedder converts text into vector embeddings.
type Embedder interface {
	// Embed returns the vector embedding for the given text.
	Embed(text string) ([]float32, error)

	// Dimensions returns the dimensionality of embeddings produced.
	Dimensions() int
}
