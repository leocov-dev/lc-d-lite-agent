"""Generate the Spike 3 PNG corpus: 1920x1080 images shaped like website
captures, from cheap (flat UI) to worst case (noise). Usage: make_corpus.py DIR"""
import math, os, random, sys
from PIL import Image, ImageDraw, ImageFilter, ImageFont

W, H = 1920, 1080
out = sys.argv[1]
os.makedirs(out, exist_ok=True)
rnd = random.Random(42)

def font(size):
    try:
        return ImageFont.load_default(size=size)
    except TypeError:
        return ImageFont.load_default()

def save(img, name):
    # compress_level 6 is zlib's default, like browser screenshots.
    img.save(os.path.join(out, name), compress_level=6)

# 1. Flat UI: header bar, cards, a few labels.
im = Image.new("RGB", (W, H), (245, 247, 250))
d = ImageDraw.Draw(im)
d.rectangle([0, 0, W, 80], fill=(32, 64, 128))
d.text((40, 20), "Lobby Display", fill="white", font=font(36))
for i in range(6):
    x, y = 60 + (i % 3) * 610, 140 + (i // 3) * 460
    d.rounded_rectangle([x, y, x + 560, y + 400], 16, fill="white", outline=(220, 224, 230), width=2)
    d.text((x + 30, y + 30), f"Card {i + 1}", fill=(40, 40, 40), font=font(32))
    d.text((x + 30, y + 120), f"{rnd.randint(10, 999)}", fill=(32, 64, 128), font=font(96))
save(im, "1-flat-ui.png")

# 2. Text-heavy dashboard: a dense table.
im = Image.new("RGB", (W, H), "white")
d = ImageDraw.Draw(im)
f = font(20)
words = "alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike".split()
for row in range(40):
    y = 20 + row * 26
    if row % 2:
        d.rectangle([0, y - 3, W, y + 23], fill=(243, 246, 250))
    for col in range(8):
        txt = f"{rnd.choice(words)} {rnd.randint(0, 99999)}" if col else f"Row {row + 1:03d}"
        d.text((20 + col * 238, y), txt, fill=(30, 30, 30) if col else (90, 90, 90), font=f)
save(im, "2-text-dashboard.png")
im.convert("RGBA").save(os.path.join(out, "2b-text-dashboard-rgba.png"), compress_level=6)

# 3. Charts with gradients and antialiased lines.
im = Image.new("RGB", (W, H))
px = im.load()
for y in range(H):
    for x in range(0, W):
        px[x, y] = (int(20 + 40 * y / H), int(30 + 60 * x / W), int(80 + 100 * (x + y) / (W + H)))
d = ImageDraw.Draw(im)
for s in range(4):
    pts = [(x, 540 + 300 * math.sin(x / (120 + s * 40) + s) * math.cos(x / 700)) for x in range(0, W, 4)]
    d.line(pts, fill=[(255, 200, 0), (0, 220, 255), (255, 80, 120), (120, 255, 120)][s], width=4)
for i in range(24):
    h = rnd.randint(50, 300)
    d.rectangle([80 + i * 75, 1040 - h, 130 + i * 75, 1040], fill=(255, 255, 255, 180))
im = im.filter(ImageFilter.SMOOTH)
save(im, "3-chart-gradient.png")

# 4. Photo-like: blurred noise plus gradients (smooth, but no flat areas).
im = Image.effect_noise((W // 8, H // 8), 90).resize((W, H), Image.BICUBIC).convert("RGB")
r, g, b = im.split()
im = Image.merge("RGB", (r, g.transpose(Image.FLIP_LEFT_RIGHT), b.transpose(Image.FLIP_TOP_BOTTOM)))
im = Image.blend(im, Image.effect_noise((W, H), 20).convert("RGB"), 0.25)
save(im, "4-photo-like.png")

# 5. Worst case: full-resolution random noise, nearly incompressible.
save(Image.frombytes("RGB", (W, H), os.urandom(W * H * 3)), "5-noise-worst.png")
