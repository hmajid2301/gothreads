"""Generate the go threads gopher art.

Usage: python3 assets/art/gopher.py [outdir]

Writes one SVG per variant into outdir (default: static/img/gopher/), plus
static/favicon.svg. Render the PNGs with:
    magick -background none -density 384 static/img/gopher/blazer.svg -resize 512x512 static/logo.png
    magick -background none -density 384 static/favicon.svg -resize 32x32 static/favicon-32x32.png
"""

import os
import sys

# Sherbet tokens (static/css/input.css), plus the plum jacket.
INK = "#3A1F3D"
PLUM = "#6B4C9A"
PERI = "#A9C1FF"
PINK = "#FFA3CF"
ORANGE = "#FF9A4D"
MINT = "#B4EBC4"
BUTTER = "#FFE380"
CREAM = "#FFE9D6"
WHITE = "#FFFFFF"
METAL = "#D9D3DF"

BODY = "M120 30 Q182 30 184 92 L186 168 Q186 186 168 188 L72 188 Q54 186 54 168 L56 92 Q58 30 120 30 Z"
EARS = '<circle cx="74" cy="48" r="14"/><circle cx="166" cy="48" r="14"/>'
LEG_L = "M74 176 L115 176 L114 222 L76 222 Z"
LEG_R = "M125 176 L166 176 L164 222 L126 222 Z"
SHOES = '<ellipse cx="92" cy="226" rx="24" ry="9"/><ellipse cx="148" cy="226" rx="24" ry="9"/>'
ARM_L = '<ellipse cx="50" cy="148" rx="12" ry="22" transform="rotate(16 50 148)"/>'
ARM_R = '<ellipse cx="190" cy="148" rx="12" ry="22" transform="rotate(-16 190 148)"/>'
HAND_L = '<circle cx="44" cy="170" r="9"/>'
HAND_R = '<circle cx="196" cy="170" r="9"/>'
# Right arm raised, for holding things up.
ARM_R_UP = '<ellipse cx="192" cy="112" rx="12" ry="22" transform="rotate(20 192 112)"/>'
HAND_R_UP = '<circle cx="200" cy="92" r="9"/>'


# ---- faces ----------------------------------------------------------------

def _cheeks_and_snout(mouth=""):
    return (
        f'<ellipse cx="120" cy="124" rx="17" ry="12" fill="{CREAM}"/>'
        f'<ellipse cx="120" cy="117" rx="7" ry="4.5" fill="{INK}" stroke="none"/>'
        f'<rect x="114" y="134" width="12" height="10" rx="2" fill="{WHITE}" stroke-width="4"/>'
        f'<ellipse cx="76" cy="122" rx="10" ry="6" fill="{PINK}" stroke="none"/>'
        f'<ellipse cx="164" cy="122" rx="10" ry="6" fill="{PINK}" stroke="none"/>'
        + mouth
    )


def face(expr="normal"):
    if expr == "happy":
        eyes = '<path d="M84 96 Q97 80 110 96 M130 96 Q143 80 156 96" fill="none" stroke-width="7"/>'
    elif expr == "confused":
        eyes = (
            f'<circle cx="97" cy="92" r="21" fill="{WHITE}"/><circle cx="143" cy="92" r="17" fill="{WHITE}"/>'
            f'<circle cx="97" cy="92" r="6" fill="{INK}" stroke="none"/><circle cx="145" cy="94" r="6" fill="{INK}" stroke="none"/>'
            '<path d="M82 62 Q96 50 110 60 M132 68 L156 68" fill="none" stroke-width="6"/>'
        )
    else:
        eyes = (
            f'<circle cx="97" cy="92" r="21" fill="{WHITE}"/><circle cx="143" cy="92" r="21" fill="{WHITE}"/>'
            f'<circle cx="101" cy="95" r="9" fill="{INK}" stroke="none"/><circle cx="147" cy="95" r="9" fill="{INK}" stroke="none"/>'
            f'<circle cx="104" cy="91" r="3" fill="{WHITE}" stroke="none"/><circle cx="150" cy="91" r="3" fill="{WHITE}" stroke="none"/>'
        )
    return f'<g transform="translate(0 -8)">{eyes}{_cheeks_and_snout()}</g>'


# ---- tops (clipped to the body) -------------------------------------------

def bowtie(c=PINK):
    return (
        f'<path d="M120 142 L104 133 L104 151 Z M120 142 L136 133 L136 151 Z" fill="{c}"/>'
        f'<circle cx="120" cy="142" r="4.5" fill="{c}"/>'
    )


def blazer_top():
    return (
        f'<rect x="0" y="138" width="240" height="80" fill="{WHITE}"/>'
        f'<path d="M0 138 L102 138 L120 176 L120 240 L0 240 Z" fill="{PLUM}"/>'
        f'<path d="M240 138 L138 138 L120 176 L120 240 L240 240 Z" fill="{PLUM}"/>'
        f'<path d="M102 138 L92 162 L110 166 Z M138 138 L148 162 L130 166 Z" fill="{PLUM}"/>'
        f'<circle cx="127" cy="178" r="3.2" fill="{BUTTER}" stroke-width="2.5"/>'
        f'<circle cx="127" cy="187" r="3.2" fill="{BUTTER}" stroke-width="2.5"/>'
        '<path d="M150 170 L172 170" stroke-width="4"/>'
        f'<path d="M150 158 L156 150 L160 157 L166 149 L170 158 Z" fill="{PINK}" stroke-width="3.5"/>'
        '<path d="M148 158 L172 158" stroke-width="4"/>'
        + bowtie()
    )


def hoodie_top():
    return (
        f'<rect x="0" y="138" width="240" height="100" fill="{PINK}"/>'
        '<path d="M0 138 L240 138"/>'
        '<path d="M108 142 L106 164 M132 142 L134 164" stroke-width="4"/>'
        f'<circle cx="106" cy="166" r="3.5" fill="{WHITE}" stroke-width="3"/>'
        f'<circle cx="134" cy="166" r="3.5" fill="{WHITE}" stroke-width="3"/>'
        '<path d="M90 172 L150 172 L156 192 L84 192 Z" fill="none" stroke-width="4"/>'
    )


def jumper_top():
    stripes = "".join(f'<rect x="0" y="{y}" width="240" height="9" fill="{PINK}" stroke="none"/>' for y in (160, 178))
    return f'<rect x="0" y="138" width="240" height="100" fill="{WHITE}"/>{stripes}<path d="M0 138 L240 138"/>'


def tee_top():
    return (
        f'<rect x="0" y="138" width="240" height="100" fill="{ORANGE}"/>'
        '<path d="M0 138 L240 138"/>'
        f'<path d="M104 138 Q120 154 136 138" fill="{MINT}" stroke-width="5"/>'
    )


def waistcoat_top():
    return (
        f'<rect x="0" y="138" width="240" height="80" fill="{WHITE}"/>'
        f'<path d="M0 138 L108 138 L120 172 L120 240 L0 240 Z" fill="{ORANGE}"/>'
        f'<path d="M240 138 L132 138 L120 172 L120 240 L240 240 Z" fill="{ORANGE}"/>'
        + "".join(f'<circle cx="127" cy="{y}" r="3" fill="{BUTTER}" stroke-width="2.5"/>' for y in (172, 182))
        + bowtie(MINT)
    )


def towel_top():
    return (
        f'<rect x="0" y="134" width="240" height="100" fill="{WHITE}"/>'
        f'<rect x="0" y="148" width="240" height="8" fill="{PINK}" stroke="none"/>'
        f'<rect x="0" y="176" width="240" height="8" fill="{PINK}" stroke="none"/>'
        '<path d="M0 134 L240 134"/>'
        '<path d="M150 134 L140 188" stroke-width="4"/>'
    )


# ---- extras drawn over the figure -----------------------------------------

def beanie():
    return (
        f'<path d="M66 62 Q66 14 120 14 Q174 14 174 62 Z" fill="{ORANGE}"/>'
        f'<rect x="58" y="52" width="124" height="20" rx="10" fill="{ORANGE}"/>'
        + "".join(f'<path d="M{x} 56 L{x} 68" stroke-width="4"/>' for x in range(72, 172, 12))
        + f'<circle cx="120" cy="12" r="11" fill="{BUTTER}"/>'
    )


def scarf():
    return (
        f'<path d="M60 130 Q120 150 180 130 L182 146 Q120 166 58 146 Z" fill="{ORANGE}"/>'
        f'<path d="M140 148 L144 184 L162 182 L158 144 Z" fill="{ORANGE}"/>'
        '<path d="M144 162 L159 161 M145 172 L161 171" stroke-width="4"/>'
    )


def bucket_hat():
    return (
        f'<path d="M74 50 Q78 14 120 14 Q162 14 166 50 Z" fill="{MINT}"/>'
        f'<path d="M48 58 Q120 36 192 58 L184 68 Q120 52 56 68 Z" fill="{MINT}"/>'
    )


def tape_measure():
    ticks = "".join(f'<path d="M{x} 138 L{x} 143" stroke-width="2.5"/>' for x in range(66, 176, 8))
    return (
        f'<path d="M58 134 Q120 152 182 134 L182 144 Q120 162 58 144 Z" fill="{BUTTER}" stroke-width="4"/>'
        f'<path d="M70 144 L66 190 L78 190 L82 146 Z" fill="{BUTTER}" stroke-width="4"/>'
        f'<path d="M170 144 L176 186 L164 186 L158 146 Z" fill="{BUTTER}" stroke-width="4"/>'
        + ticks
    )


def needle(x1=214, y1=56, x2=198, y2=176, thread=PINK):
    return (
        f'<path d="M{x1} {y1} L{x2} {y2}" stroke="{INK}" stroke-width="12"/>'
        f'<path d="M{x1} {y1} L{x2} {y2}" stroke="{METAL}" stroke-width="5"/>'
        f'<path d="M{x1 - 2} {y1 + 12} Q{x1 + 26} {y1 - 24} {x1 + 18} {y1 + 40} Q{x1 + 10} {y1 + 90} {x2 - 10} {y2 + 20}" '
        f'fill="none" stroke="{thread}" stroke-width="5"/>'
    )


def hanger():
    # Hook sits in the raised right hand; the empty hanger dangles out to the side.
    return (
        '<path d="M204 92 Q204 74 214 74 Q224 76 222 86" fill="none" stroke-width="5"/>'
        '<path d="M204 100 L180 132 L240 132 Z" fill="none" stroke-width="5"/>'
    )


def tangled_thread():
    return (
        f'<path d="M40 150 Q90 120 140 160 Q190 200 200 140 Q206 100 150 120 Q100 140 70 180 '
        f'Q60 200 100 196 Q150 190 190 170" fill="none" stroke="{ORANGE}" stroke-width="5"/>'
        f'<circle cx="40" cy="150" r="10" fill="{ORANGE}"/>'
    )


def question_sticker():
    return (
        '<g transform="rotate(12 206 40)">'
        f'<circle cx="209" cy="43" r="22" fill="{INK}"/><circle cx="206" cy="40" r="22" fill="{BUTTER}"/>'
        f'<text x="206" y="50" text-anchor="middle" font-family="Fredoka, sans-serif" font-weight="700" '
        f'font-size="28" fill="{INK}" stroke="none">?</text></g>'
    )


# ---- figure ---------------------------------------------------------------

def figure(
    top, sleeves, trousers=BUTTER, shoes=INK, expr="normal", over="", under="", arm_up=False, shorts=False, bare_feet=False
):
    arm_r, hand_r = (ARM_R_UP, HAND_R_UP) if arm_up else (ARM_R, HAND_R)
    arms = ARM_L + arm_r
    hands = HAND_L + hand_r
    feet = SHOES if not bare_feet else SHOES.replace('rx="24"', 'rx="18"')
    silhouette = EARS + f'<path d="{BODY}"/><path d="{LEG_L}"/><path d="{LEG_R}"/>' + feet + arms + hands
    if shorts:
        legs = (
            f'<g fill="{PERI}"><path d="{LEG_L}"/><path d="{LEG_R}"/></g>'
            f'<g fill="{trousers}"><path d="M74 176 L115 176 L115 200 L75 200 Z"/><path d="M125 176 L166 176 L165 200 L125 200 Z"/></g>'
        )
    else:
        legs = f'<g fill="{trousers}"><path d="{LEG_L}"/><path d="{LEG_R}"/></g>'
    return (
        f'<g transform="translate(7 7)" fill="{INK}">{silhouette}</g>'
        f'<g fill="{PERI}">{EARS}</g>'
        + legs
        + f'<g fill="{CREAM if bare_feet else shoes}">{feet}</g>'
        + f'<path d="{BODY}" fill="{PERI}"/>'
        + f'<g clip-path="url(#body)">{top}</g>'
        + f'<path d="{BODY}" fill="none"/>'
        + face(expr)
        + under
        + f'<g fill="{sleeves}">{arms}</g><g fill="{CREAM}">{hands}</g>'
        + over
    )


def head(top, expr="normal", over=""):
    return (
        f'<g fill="{PERI}">{EARS}<path d="{BODY}"/></g>'
        + f'<g clip-path="url(#body)">{top}</g>'
        + f'<path d="{BODY}" fill="none"/>'
        + face(expr)
        + over
    )


def doc(inner, label, viewbox="20 -4 220 254", size=(440, 508), stroke=6):
    w, h = size
    return (
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{viewbox}" width="{w}" height="{h}" role="img" aria-label="{label}">'
        f'<defs><clipPath id="body"><path d="{BODY}"/></clipPath></defs>'
        f'<g stroke="{INK}" stroke-width="{stroke}" stroke-linejoin="round" stroke-linecap="round">{inner}</g>'
        "</svg>\n"
    )


VARIANTS = {
    # Login rotation.
    "blazer": lambda: doc(figure(blazer_top(), PLUM), "Gopher in a plum blazer"),
    "hoodie": lambda: doc(figure(hoodie_top(), PINK, trousers=PLUM), "Gopher in a pink hoodie"),
    "beanie": lambda: doc(
        figure(jumper_top(), WHITE, trousers=PLUM, over=scarf()) + beanie(), "Gopher in a beanie and scarf"
    ),
    "bucket-hat": lambda: doc(
        figure(tee_top(), ORANGE, shorts=True, shoes=MINT) + bucket_hat(), "Gopher in a bucket hat and tee"
    ),
    "tailor": lambda: doc(
        figure(waistcoat_top(), WHITE, trousers=PLUM, over=tape_measure() + needle()), "Gopher tailor with a needle"
    ),
    # Page states.
    "empty-wardrobe": lambda: doc(
        figure(blazer_top(), PLUM, arm_up=True, expr="confused", under=hanger()),
        "Gopher holding an empty hanger",
        viewbox="20 -4 228 254",
    ),
    "empty-outfits": lambda: doc(
        figure(towel_top(), PERI, trousers=PERI, bare_feet=True, expr="confused"), "Gopher in a towel"
    ),
    "not-found": lambda: doc(
        figure(hoodie_top(), PINK, trousers=PLUM, expr="confused", over=tangled_thread()) + question_sticker(),
        "Gopher tangled in thread",
    ),
    "happy": lambda: doc(head(blazer_top(), expr="happy"), "Happy gopher", viewbox="40 24 160 160", size=(64, 64), stroke=8),
}


def favicon():
    return doc(head(blazer_top()), "go threads", viewbox="40 24 160 160", size=(64, 64), stroke=8)


def main(outdir):
    os.makedirs(outdir, exist_ok=True)
    for name, fn in VARIANTS.items():
        with open(os.path.join(outdir, f"{name}.svg"), "w") as f:
            f.write(fn())
    static = os.path.normpath(os.path.join(outdir, "..", ".."))
    with open(os.path.join(static, "favicon.svg"), "w") as f:
        f.write(favicon())


if __name__ == "__main__":
    root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    main(sys.argv[1] if len(sys.argv) > 1 else os.path.join(root, "static", "img", "gopher"))
