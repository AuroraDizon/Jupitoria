"""Makes the moving background: Jupiter's clouds. Bands of color are stirred for a long time by winds like
Jupiter's (jets that blow opposite ways, storms, and eddies of every size), which draws them out into the
fine threads seen in close-up pictures. Everything wraps round, so it can drift for ever.

Writes web/clouds.webp (the clouds) and web/winds.png (the same winds, for sky.js to keep them moving).
Run from the repository's top folder: python tools/clouds.py   (needs Pillow and numpy)"""
import sys
import numpy as np
from PIL import Image

W, H = (3072, 1920) if len(sys.argv) < 2 else (1536, 960)
rng = np.random.default_rng(79)
yy, xx = np.mgrid[0:H, 0:W].astype(np.float32)
u, v = xx / W, yy / H                       # 0..1
fx = np.fft.fftfreq(W, 1 / W)[None, :]; fy = np.fft.fftfreq(H, 1 / H)[:, None]
K = np.hypot(fx * H / W * 1.0, fy) + 1e-6   # waves per picture height, the same both ways

def field(lo, hi, slope, stretch=1.0):
    """smooth random hills between two sizes, wrapping round"""
    k = np.hypot(fx * H / W * stretch, fy) + 1e-6
    spec = np.fft.fft2(rng.standard_normal((H, W))) * k ** slope * np.exp(-(lo / k) ** 4) * np.exp(-(k / hi) ** 2)
    f = np.real(np.fft.ifft2(spec)); return ((f - f.mean()) / f.std()).astype(np.float32)

def wrap(d): return d - np.round(d)

# ---- the winds, from hills whose slopes are the wind (so nothing piles up)
jets = .055 * np.cos(2 * np.pi * (3 * v + .08)) + .022 * np.cos(2 * np.pi * (5 * v + .31))
hills = jets.astype(np.float32) + .0135 * field(2.0, 6, -2.2, .7) + .0030 * field(6, 15, -2.0, .8)
storms = [(.70, .60, .105, -.034), (.23, .30, .060, .017), (.42, .80, .050, -.013), (.90, .22, .042, .010), (.08, .69, .036, -.008), (.55, .16, .034, .008), (.33, .55, .028, -.006), (.83, .88, .034, .008)]
for x, y, r, a in storms:
    dx, dy = wrap(u - x) * W / H / 1.45, wrap(v - y)
    hills += (a * np.exp(-(dx * dx + dy * dy) / (r * r))).astype(np.float32)
gy = (np.roll(hills, -1, 0) - np.roll(hills, 1, 0)) * H / 2
gx = (np.roll(hills, -1, 1) - np.roll(hills, 1, 1)) * H / 2
VX, VY = gy * H, -gx * H                    # pixels per unit of time
print("wind", float(np.hypot(VX, VY).max()), float(np.hypot(VX, VY).mean()))

def look(f, x, y):
    x0, y0 = np.floor(x), np.floor(y); a, b = (x - x0), (y - y0)
    x0 = x0.astype(np.int32) % W; y0 = y0.astype(np.int32) % H; x1, y1 = (x0 + 1) % W, (y0 + 1) % H
    if f.ndim == 3: a, b = a[..., None], b[..., None]
    return (f[y0, x0] * (1 - a) + f[y0, x1] * a) * (1 - b) + (f[y1, x0] * (1 - a) + f[y1, x1] * a) * b

# ---- where each bit of cloud came from
def back(time, steps):
    x, y = xx.copy(), yy.copy(); h = time / steps
    for _ in range(steps):
        mx, my = x - VX_(x, y) * h / 2, y - VY_(x, y) * h / 2
        x, y = x - VX_(mx, my) * h, y - VY_(mx, my) * h
    return x, y
VX_ = lambda x, y: look(VX, x, y); VY_ = lambda x, y: look(VY, x, y)
x1, y1 = back(.40, 90)                      # long threads
x2, y2 = back(.13, 30)                      # younger, softer clouds over them

# ---- what color it had there: bands, a little uneven
def bands(x, y, rough):
    q = y / H
    b = .5 + .26 * np.cos(2 * np.pi * (3 * q + .02)) + .15 * np.cos(2 * np.pi * (7 * q + .4)) + .10 * np.cos(2 * np.pi * (13 * q + .7))
    return b + look(rough, x, y)
R1 = .115 * field(3, 14, -1.4, .35) + .035 * field(12, 45, -1.0, .35)
R2 = .11 * field(3, 16, -1.4, .4)
b = .68 * bands(x1, y1, R1) + .32 * bands(x2, y2, R2)
tint = look(field(1.2, 5, -1.5, .6), x1, y1) # where it leans to rose or to blue

STOPS = [(-.05, "3a2b45"), (.12, "5d3f56"), (.25, "8a5358"), (.37, "bd7a62"), (.48, "dfa27e"), (.58, "efc6a2"), (.68, "f6e2cc"), (.78, "efe6e2"), (.88, "c9d3e2"), (.99, "97b0cc"), (1.12, "6b89ad")]
pos = np.array([p for p, _ in STOPS]); rgb = np.array([[int(c[i:i + 2], 16) for i in (0, 2, 4)] for _, c in STOPS]) / 255
col = np.stack([np.interp(b, pos, rgb[:, i]) for i in range(3)], -1).astype(np.float32)
t = np.tanh(tint * .8)[..., None]
col = col * (1 + np.clip(t, 0, 1) * np.array([.05, -.04, .02], np.float32) + np.clip(-t, 0, 1) * np.array([.0, -.035, .06], np.float32))
# the great storm keeps its warm heart
dx, dy = wrap(u - storms[0][0]) * W / H / 1.45, wrap(v - storms[0][1]); s = np.exp(-((dx * dx + dy * dy) / (.075 ** 2)) ** 1.4)[..., None]
col = col * (1 - .5 * s) + .5 * s * (col.mean(-1, keepdims=True) * np.array([1.34, .84, .66], np.float32))
# sunlight from the upper left gives the cloud tops height
top = np.real(np.fft.ifft2(np.fft.fft2(b) * np.exp(-(K / 70) ** 2))).astype(np.float32)
relief = (np.roll(top, 2, 1) - np.roll(top, -2, 1)) * .55 + (np.roll(top, 2, 0) - np.roll(top, -2, 0)) * .75
soft = np.real(np.fft.ifft2(np.fft.fft2(b) * np.exp(-(K / 60) ** 2))).astype(np.float32)
col = col * (1 + .20 * np.tanh(-relief * W / 1024 * 3.2))[..., None] * (1 + .22 * np.clip(b - soft, -.5, .5))[..., None]
im = Image.fromarray((np.clip(col, 0, 1) * 255).astype("uint8"), "RGB")
im = im.resize((W * 2 // 3, H * 2 // 3), Image.LANCZOS)
im.save("web/clouds.webp", quality=82, method=6)
# the winds, small: red across, green down, 128 is still
m = float(np.percentile(np.hypot(VX, VY), 99.5)); w = np.stack([np.clip(VX / m, -1, 1), np.clip(VY / m, -1, 1), np.zeros_like(VX)], -1)
q = W // 512; small = w.reshape(H // q, q, W // q, q, 3).mean((1, 3))
Image.fromarray(((small * .5 + .5) * 255).round().astype("uint8"), "RGB").save("web/winds.png")
