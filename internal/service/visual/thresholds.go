package visual

// Cosine thresholds from the embedding spike; the duplicate one is provisional, see the logged scores.
const (
	DuplicateMin   = 0.92
	DuplicateLimit = 3

	SimilarMin        = 0.70
	SimilarLimit      = 8
	SimilarTopUpBelow = 3

	TextMin   = 0.68
	TextLimit = 8

	PhotoMin   = 0.70
	PhotoLimit = 8

	ProductMin   = 0.80
	ProductLimit = 3

	StyleLookAlikeMin = 0.70
	StyleClusterMin   = 0.92
)
