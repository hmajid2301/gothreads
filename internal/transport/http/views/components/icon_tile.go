package components

type IconTileFill string

const (
	IconTilePrimary      IconTileFill = "primary"
	IconTilePrimaryLight IconTileFill = "primary-light"
	IconTileAccent       IconTileFill = "accent"
	IconTileAccentLight  IconTileFill = "accent-light"
	IconTileSecondary    IconTileFill = "secondary"
	IconTileInfo         IconTileFill = "info"
	IconTileHighlight    IconTileFill = "highlight"
)

type IconTileSize string

const (
	IconTileSmall  IconTileSize = "sm"
	IconTileMedium IconTileSize = "md"
)

type IconTileInput struct {
	Fill  IconTileFill
	Size  IconTileSize
	Glyph string
}
