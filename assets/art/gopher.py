"""Generate the go threads gopher logo.

Usage: python3 assets/art/gopher.py [outdir]
Writes gopher.svg and favicon.svg next to this script (or into outdir). Render with:
    magick -background none -density 384 assets/art/gopher.svg -resize 512x512 static/logo.png
    cp assets/art/favicon.svg static/favicon.svg
    magick -background none -density 384 assets/art/favicon.svg -resize 32x32 static/favicon-32x32.png
"""

import os
import sys

# Sherbet tokens (static/css/input.css), plus the plum jacket.
INK = "#3A1F3D"
PLUM = "#6B4C9A"
PERI = "#A9C1FF"
PINK = "#FFA3CF"
BUTTER = "#FFE380"
CREAM = "#FFE9D6"
WHITE = "#FFFFFF"

BODY = "M120 30 Q182 30 184 92 L186 168 Q186 186 168 188 L72 188 Q54 186 54 168 L56 92 Q58 30 120 30 Z"
EARS = '<circle cx="74" cy="48" r="14"/><circle cx="166" cy="48" r="14"/>'
LEG_L = "M74 176 L115 176 L114 222 L76 222 Z"
LEG_R = "M125 176 L166 176 L164 222 L126 222 Z"
SHOES = '<ellipse cx="92" cy="226" rx="24" ry="9"/><ellipse cx="148" cy="226" rx="24" ry="9"/>'
ARMS = (
    '<ellipse cx="50" cy="148" rx="12" ry="22" transform="rotate(16 50 148)"/>'
    '<ellipse cx="190" cy="148" rx="12" ry="22" transform="rotate(-16 190 148)"/>'
)
HANDS = '<circle cx="44" cy="170" r="9"/><circle cx="196" cy="170" r="9"/>'


def face():
    return (
        '<g transform="translate(0 -8)">'
        f'<circle cx="97" cy="92" r="21" fill="{WHITE}"/><circle cx="143" cy="92" r="21" fill="{WHITE}"/>'
        f'<circle cx="101" cy="95" r="9" fill="{INK}" stroke="none"/><circle cx="147" cy="95" r="9" fill="{INK}" stroke="none"/>'
        f'<circle cx="104" cy="91" r="3" fill="{WHITE}" stroke="none"/><circle cx="150" cy="91" r="3" fill="{WHITE}" stroke="none"/>'
        f'<ellipse cx="120" cy="124" rx="17" ry="12" fill="{CREAM}"/>'
        f'<ellipse cx="120" cy="117" rx="7" ry="4.5" fill="{INK}" stroke="none"/>'
        f'<rect x="114" y="134" width="12" height="10" rx="2" fill="{WHITE}" stroke-width="4"/>'
        f'<ellipse cx="76" cy="122" rx="10" ry="6" fill="{PINK}" stroke="none"/>'
        f'<ellipse cx="164" cy="122" rx="10" ry="6" fill="{PINK}" stroke="none"/>'
        "</g>"
    )


def jacket():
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
        f'<path d="M120 142 L104 133 L104 151 Z M120 142 L136 133 L136 151 Z" fill="{PINK}"/>'
        f'<circle cx="120" cy="142" r="4.5" fill="{PINK}"/>'
    )


def gopher():
    silhouette = EARS + f'<path d="{BODY}"/><path d="{LEG_L}"/><path d="{LEG_R}"/>' + SHOES + ARMS + HANDS
    return (
        f'<g transform="translate(7 7)" fill="{INK}">{silhouette}</g>'
        f'<g fill="{PERI}">{EARS}</g>'
        f'<g fill="{BUTTER}"><path d="{LEG_L}"/><path d="{LEG_R}"/></g>'
        f'<g fill="{INK}">{SHOES}</g>'
        f'<path d="{BODY}" fill="{PERI}"/>'
        f'<g clip-path="url(#body)">{jacket()}</g>'
        f'<path d="{BODY}" fill="none"/>'
        + face()
        + f'<g fill="{PLUM}">{ARMS}</g><g fill="{CREAM}">{HANDS}</g>'
    )


def svg():
    return (
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="28 14 196 236" width="392" height="472" '
        'role="img" aria-label="Gopher in a plum blazer and yellow trousers">'
        f'<defs><clipPath id="body"><path d="{BODY}"/></clipPath></defs>'
        f'<g stroke="{INK}" stroke-width="6" stroke-linejoin="round" stroke-linecap="round">{gopher()}</g>'
        "</svg>\n"
    )


def favicon():
    """Head and bow tie only, square, so it stays readable at 16-32px."""
    head = EARS + f'<path d="{BODY}"/>'
    return (
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="40 24 160 160" width="64" height="64">'
        f'<defs><clipPath id="body"><path d="{BODY}"/></clipPath></defs>'
        f'<g stroke="{INK}" stroke-width="8" stroke-linejoin="round" stroke-linecap="round">'
        f'<g fill="{PERI}">{head}</g>'
        f'<g clip-path="url(#body)">{jacket()}</g>'
        f'<path d="{BODY}" fill="none"/>'
        + face()
        + "</g></svg>\n"
    )


def main(outdir):
    os.makedirs(outdir, exist_ok=True)
    for name, body in {"gopher.svg": svg(), "favicon.svg": favicon()}.items():
        with open(os.path.join(outdir, name), "w") as f:
            f.write(body)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else os.path.dirname(os.path.abspath(__file__)))
