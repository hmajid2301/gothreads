package components

import (
	"hash/fnv"

	"github.com/gofrs/uuid/v5"
)

var outfitCardFacts = []string{
	"Denim takes its name from serge de Nîmes, a fabric from Nîmes, France.",
	"Levi Strauss and Jacob Davis patented copper-riveted work trousers in 1873, the forerunner of blue jeans.",
	"Denim is a warp-faced twill: indigo warp yarns over undyed weft, which is why the inside looks lighter.",
	"Indigo coats only the outside of denim yarn, so the white core shows through as jeans wear and fade.",
	"Selvedge denim is woven on shuttle looms, which leave a self-finished edge that will not fray.",
	"Chambray is a plain weave with a coloured warp and a white weft, lighter than denim.",
	"Cotton is a seed fibre: it grows in the boll that surrounds the seeds of the cotton plant.",
	"Linen is spun from the fibres of the flax plant.",
	"Linen and cotton are both stronger wet than dry.",
	"Silk is a protein fibre spun by silkworm caterpillars to build their cocoons.",
	"Cashmere is the soft undercoat of cashmere goats; the name comes from the Kashmir region.",
	"Mohair comes from the Angora goat, while angora wool comes from the Angora rabbit.",
	"Merino wool comes from the merino sheep, a breed developed in Spain.",
	"Wool fibres have a natural crimp that traps air, which is why wool keeps you warm.",
	"Wool is naturally flame-resistant: it is hard to ignite and tends to put itself out.",
	"Worsted cloth is spun from long, combed wool fibres and is named after Worstead, a village in Norfolk.",
	"Fulling shrinks and mats woven wool so the cloth becomes denser, warmer and more wind-resistant.",
	"Felt is made by matting fibres together with heat, moisture and pressure, with no weaving at all.",
	"Super numbers on suit cloth, such as Super 120s, describe how fine the wool fibres are.",
	"Harris Tweed must be handwoven by islanders in the Outer Hebrides, under the Harris Tweed Act 1993.",
	"Herringbone is a broken twill whose zigzag looks like the skeleton of a herring.",
	"Twill weaves make diagonal ribs; a plain weave simply passes each thread over one and under one.",
	"Corduroy ridges are called wales: the fewer wales per inch, the wider each ridge.",
	"Seersucker puckers because some warp threads are woven slack and others tight.",
	"Seersucker comes from the Persian shir o shakar, meaning milk and sugar.",
	"Oxford cloth is a basketweave cotton, the classic fabric of the button-down shirt.",
	"Madras is a light cotton check named after the Indian city now called Chennai.",
	"Jersey knit fabric is named after Jersey, one of the Channel Islands.",
	"The Aran jumper takes its name from the Aran Islands off the west coast of Ireland.",
	"Fair Isle knitting is named after Fair Isle, one of the Shetland Islands.",
	"Nylon was developed at DuPont by Wallace Carothers' team in the 1930s.",
	"Polyester fibre was patented in 1941 by John Whinfield and James Dickson of the Calico Printers' Association.",
	"Viscose rayon is a regenerated cellulose fibre, usually made from wood pulp.",
	"Elastane, sold as Lycra and called spandex in the US, can stretch several times its length and spring back.",
	"Mercerised cotton is treated with caustic soda, which makes it stronger and gives it a soft sheen.",
	"Gore-Tex is a waterproof, breathable membrane made from expanded PTFE.",
	"Thomas Burberry invented gabardine, a tightly woven, weatherproof twill, in 1879.",
	"The trench coat is named after its use by British officers in the trenches of the First World War.",
	"Khaki comes from the Persian and Urdu word for dust; the British Army adopted the colour in India.",
	"The cardigan is named after the 7th Earl of Cardigan, who led the Charge of the Light Brigade.",
	"The raglan sleeve is named after Lord Raglan, the British commander in the Crimean War.",
	"The balaclava is named after Balaklava in Crimea, where British troops fought in 1854.",
	"Wellington boots are named after the 1st Duke of Wellington, who had his Hessian boots adapted.",
	"The fedora takes its name from Fédora, an 1882 play by Victorien Sardou.",
	"Panama hats are made in Ecuador, woven from toquilla straw.",
	"Oxford shoes have closed lacing: the eyelet tabs are stitched under the vamp.",
	"Derby shoes have open lacing: the eyelet tabs are stitched on top of the vamp.",
	"Goodyear welting is named after Charles Goodyear Jr., who invented the machine; it lets shoes be resoled.",
	"Shell cordovan leather comes from a dense layer under the hide of a horse's hindquarters.",
	"The modern zip was patented by Gideon Sundback in 1917.",
}

func outfitCardFact(id uuid.UUID) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte("fact"))
	_, _ = h.Write(id.Bytes())
	return outfitCardFacts[h.Sum64()%uint64(len(outfitCardFacts))]
}
