package outfitformula

import (
	"bytes"
	"slices"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/formality"
)

const DefaultCap = 10_000

const (
	VerdictClash = "clash"
	VerdictFine  = "fine"
)

type Slot int

const (
	SlotTop Slot = iota
	SlotBottom
	SlotDress
	SlotShoes
	SlotLayer
)

type Piece struct {
	ID        uuid.UUID
	Slot      Slot
	Swatch    string
	Formality string
	Seasons   []string
}

type Override struct {
	A, B    string
	Verdict string
}

type Input struct {
	Pieces    []Piece
	Overrides []Override
	Cap       int
}

type Rejections struct {
	Season, Formality, Pattern, Colour int
}

func (r Rejections) Total() int {
	return r.Season + r.Formality + r.Pattern + r.Colour
}

type Result struct {
	Valid    int
	Good, OK int
	Rejected Rejections
	Layers   int
	Capped   bool
}

const allSeasons uint8 = 0b1111

const (
	noRank  int = -1
	neutral int = -1
)

var seasonBits = map[string]uint8{"spring": 1, "summer": 2, "autumn": 4, "winter": 8}

type prepared struct {
	id      uuid.UUID
	swatch  int
	rank    int
	seasons uint8
	pattern bool
}

type core struct {
	seasons  uint8
	min, max int
}

func (c core) with(p prepared) core {
	c.seasons &= p.seasons
	if p.rank != noRank {
		c.min = min(c.min, p.rank)
		c.max = max(c.max, p.rank)
	}
	return c
}

func (c core) formalityOK() bool {
	return c.max == noRank || c.max-c.min <= 1
}

var emptyCore = core{seasons: allSeasons, min: len(formality.Values), max: noRank}

type rejection int

const (
	passed rejection = iota
	bySeason
	byFormality
	byPattern
	byColour
)

type evaluator struct {
	levels                        [][]Level
	tops, bottoms, dresses, shoes []prepared
	layers                        []prepared
	cap                           int
}

func newEvaluator(in Input, skip uuid.UUID) *evaluator {
	e := &evaluator{levels: applyOverrides(in.Overrides), cap: in.Cap}
	if e.cap <= 0 {
		e.cap = DefaultCap
	}
	for _, p := range in.Pieces {
		if p.ID == skip && skip != uuid.Nil {
			continue
		}
		pp := prepare(p)
		switch p.Slot {
		case SlotTop:
			e.tops = append(e.tops, pp)
		case SlotBottom:
			e.bottoms = append(e.bottoms, pp)
		case SlotDress:
			e.dresses = append(e.dresses, pp)
		case SlotShoes:
			e.shoes = append(e.shoes, pp)
		case SlotLayer:
			e.layers = append(e.layers, pp)
		}
	}
	for _, s := range [][]prepared{e.tops, e.bottoms, e.dresses, e.shoes, e.layers} {
		slices.SortFunc(s, func(a, b prepared) int { return bytes.Compare(a.id[:], b.id[:]) })
	}
	return e
}

func prepare(p Piece) prepared {
	out := prepared{id: p.ID, swatch: neutral, rank: noRank, seasons: allSeasons, pattern: IsPattern(p.Swatch)}
	if i, ok := swatchIndex[p.Swatch]; ok {
		out.swatch = i
	}
	if r, ok := formality.Rank(p.Formality); ok {
		out.rank = r
	}
	var mask uint8
	for _, s := range p.Seasons {
		mask |= seasonBits[s]
	}
	if mask != 0 {
		out.seasons = mask
	}
	return out
}

func applyOverrides(overrides []Override) [][]Level {
	if len(overrides) == 0 {
		return matrix
	}
	levels := make([][]Level, len(matrix))
	for i := range matrix {
		levels[i] = slices.Clone(matrix[i])
	}
	for _, o := range overrides {
		i, okA := swatchIndex[o.A]
		j, okB := swatchIndex[o.B]
		if !okA || !okB || (IsPattern(o.A) && IsPattern(o.B)) {
			continue
		}
		var l Level
		switch o.Verdict {
		case VerdictFine:
			l = LevelGood
		case VerdictClash:
			l = LevelClash
		default:
			continue
		}
		levels[i][j], levels[j][i] = l, l
	}
	return levels
}

func (e *evaluator) level(a, b prepared) Level {
	if a.swatch == neutral || b.swatch == neutral {
		return LevelGood
	}
	return e.levels[a.swatch][b.swatch]
}

// pair holds the top–bottom checks that don't depend on the shoes.
type pair struct {
	core    core
	pattern bool
	level   Level
	pieces  [2]prepared
}

func (e *evaluator) pairOf(top, bottom prepared) pair {
	return pair{
		core:    emptyCore.with(top).with(bottom),
		pattern: top.pattern && bottom.pattern,
		level:   e.level(top, bottom),
		pieces:  [2]prepared{top, bottom},
	}
}

func (e *evaluator) dressPair(dress prepared) pair {
	return pair{core: emptyCore.with(dress), level: LevelGood, pieces: [2]prepared{dress, {swatch: neutral}}}
}

func (p pair) judge(shoes prepared) (core, rejection) {
	c := p.core.with(shoes)
	switch {
	case c.seasons == 0:
		return c, bySeason
	case !c.formalityOK():
		return c, byFormality
	case p.pattern:
		return c, byPattern
	case p.level == LevelClash:
		return c, byColour
	}
	return c, passed
}

func (e *evaluator) pairs() []pair {
	out := make([]pair, 0, len(e.tops)*len(e.bottoms)+len(e.dresses))
	for _, t := range e.tops {
		for _, b := range e.bottoms {
			out = append(out, e.pairOf(t, b))
		}
	}
	for _, d := range e.dresses {
		out = append(out, e.dressPair(d))
	}
	return out
}

func (e *evaluator) layerFits(layer prepared, p pair, c core) bool {
	if layer.seasons&c.seasons == 0 {
		return false
	}
	if layer.rank != noRank && c.max != noRank && (layer.rank < c.max-1 || layer.rank > c.min+1) {
		return false
	}
	for _, piece := range p.pieces {
		if e.level(layer, piece) == LevelClash {
			return false
		}
	}
	return true
}

func Count(in Input) Result {
	e := newEvaluator(in, uuid.Nil)
	var res Result
	open := slices.Clone(e.layers)
	for _, p := range e.pairs() {
		for _, s := range e.shoes {
			c, why := p.judge(s)
			switch why {
			case bySeason:
				res.Rejected.Season++
				continue
			case byFormality:
				res.Rejected.Formality++
				continue
			case byPattern:
				res.Rejected.Pattern++
				continue
			case byColour:
				res.Rejected.Colour++
				continue
			}
			res.Valid++
			if p.level == LevelOK {
				res.OK++
			} else {
				res.Good++
			}
			open = slices.DeleteFunc(open, func(l prepared) bool { return e.layerFits(l, p, c) })
			if res.Valid >= e.cap {
				res.Capped = true
				res.Layers = len(e.layers) - len(open)
				return res
			}
		}
	}
	res.Layers = len(e.layers) - len(open)
	return res
}

func NewCores(in Input, candidate Piece) int {
	e := newEvaluator(in, candidate.ID)
	ps, shoes := e.candidateCores(prepare(candidate), candidate.Slot)
	return e.countValid(ps, shoes)
}

func Partners(in Input, candidate Piece) []uuid.UUID {
	e := newEvaluator(in, candidate.ID)
	ps, shoes := e.candidateCores(prepare(candidate), candidate.Slot)
	var out []uuid.UUID
	add := func(p prepared) {
		if p.id != uuid.Nil && p.id != candidate.ID && !slices.Contains(out, p.id) {
			out = append(out, p.id)
		}
	}
	n := 0
	for _, p := range ps {
		for _, s := range shoes {
			if _, why := p.judge(s); why != passed {
				continue
			}
			add(p.pieces[0])
			add(p.pieces[1])
			add(s)
			if n++; n >= e.cap {
				return out
			}
		}
	}
	return out
}

func (e *evaluator) candidateCores(c prepared, slot Slot) ([]pair, []prepared) {
	var ps []pair
	switch slot {
	case SlotTop:
		for _, b := range e.bottoms {
			ps = append(ps, e.pairOf(c, b))
		}
	case SlotBottom:
		for _, t := range e.tops {
			ps = append(ps, e.pairOf(t, c))
		}
	case SlotDress:
		ps = []pair{e.dressPair(c)}
	case SlotShoes:
		return e.pairs(), []prepared{c}
	default:
		return nil, nil
	}
	return ps, e.shoes
}

func (e *evaluator) countValid(ps []pair, shoes []prepared) int {
	n := 0
	for _, p := range ps {
		for _, s := range shoes {
			if _, why := p.judge(s); why == passed {
				n++
				if n >= e.cap {
					return n
				}
			}
		}
	}
	return n
}
