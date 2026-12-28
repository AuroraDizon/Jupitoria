"""Draws Jupitoria's logo: Jupiter from NASA's Cassini map (PIA07782, public domain), wrapped round a
globe and lit from the upper left. Writes the window's pictures and jupitoria.ico.
Run from the repository's top folder: python tools/logo.py   (needs Pillow and numpy)"""
import io, struct
import numpy as np
from PIL import Image

src = np.asarray(Image.open("tools/jupiter.webp").convert("RGB")).astype(float) / 255
H, W, _ = src.shape

def globe(n, turn=2.2, tilt=-0.12, ss=3):
    N = n * ss
    y, x = np.mgrid[0:N, 0:N]
    R = N * 0.485
    X, Y = (x + .5 - N / 2) / R, (y + .5 - N / 2) / R
    r2 = X * X + Y * Y
    Z = np.sqrt(np.clip(1 - r2, 0, 1))
    c, s = np.cos(tilt), np.sin(tilt)                     # lean it a little
    x1, y1 = X * c - Y * s, X * s + Y * c
    lon = np.arctan2(x1, Z) + turn
    lat = np.arcsin(np.clip(y1, -1, 1))
    u = (lon / (2 * np.pi) % 1) * W - .5
    v = np.clip((lat / np.pi + .5) * H - .5, 0, H - 1.001)
    x0, y0 = np.floor(u).astype(int), np.floor(v).astype(int)
    fx, fy = (u - x0)[..., None], (v - y0)[..., None]
    p = lambda a, b: src[np.clip(b, 0, H - 1), a % W]
    t = (p(x0, y0) * (1 - fx) + p(x0 + 1, y0) * fx) * (1 - fy) + (p(x0, y0 + 1) * (1 - fx) + p(x0 + 1, y0 + 1) * fx) * fy
    m = t.mean(axis=2, keepdims=True)
    t = np.clip(m + (t - m) * 1.35, 0, 1)                 # a touch richer
    t = np.clip((t - .46) * 1.28 + .5, 0, 1)
    L = np.array([-.52, -.5, .69]); L /= np.linalg.norm(L)
    d = np.clip(X * L[0] + Y * L[1] + Z * L[2], 0, 1)
    light = .15 + 1.05 * d ** .85
    rim = (1 - Z) ** 3 * np.clip(d * 1.6, 0, 1)           # sunlight in the haze at the edge
    out = np.clip(t * light[..., None] + rim[..., None] * np.array([.55, .42, .28]), 0, 1)
    a = np.clip((1 - np.sqrt(r2)) * R + .5, 0, 1)
    im = Image.fromarray((np.dstack([out, a]) * 255).astype("uint8"), "RGBA")
    return im.resize((n, n), Image.LANCZOS)

if __name__ == "__main__":
    import sys
    turn = float(sys.argv[1]) if len(sys.argv) > 1 else 2.45
    big = globe(512, turn)
    big.save("icon.png")
    for n in (64, 256):
        big.resize((n, n), Image.LANCZOS).save(f"web/icon-{n}.png")
    S = [16, 20, 24, 32, 40, 48, 64, 128, 256]
    D = []
    for n in S:
        b = io.BytesIO(); big.resize((n, n), Image.LANCZOS).save(b, "PNG"); D.append(b.getvalue())
    out, off = struct.pack("<HHH", 0, 1, len(S)), 6 + 16 * len(S)
    for s, d in zip(S, D):
        out += struct.pack("<BBBBHHII", s % 256, s % 256, 0, 0, 1, 32, len(d), off); off += len(d)
    open("jupitoria.ico", "wb").write(out + b"".join(D))
