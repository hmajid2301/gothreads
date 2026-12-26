package achievements

import "context"

const KindFirstOutfitPhoto Kind = "first_outfit_photo"

func init() { register(firstOutfitPhoto{}) }

type firstOutfitPhoto struct{}

func (firstOutfitPhoto) Kind() Kind { return KindFirstOutfitPhoto }

func (firstOutfitPhoto) Evaluate(_ context.Context, snap Snapshot) ([]Award, error) {
	for _, e := range snap.Entries {
		if e.PhotoURL != "" {
			return []Award{{Kind: KindFirstOutfitPhoto, OutfitID: e.OutfitID, EarnedOn: e.WornOn}}, nil
		}
	}
	return nil, nil
}

func (firstOutfitPhoto) Progress(context.Context, Snapshot) []Progress { return nil }
