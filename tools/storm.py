"""Jupitoria's logo: a see-through folder as the eye of Jupiter's Great Red Spot. Used by tools/emblem.py, whose folder this is."""
import numpy as np
from scipy.ndimage import map_coordinates
from emblem import N, flat, folder, pic, put, size
from PIL import Image
import logo
CX, CY = 535, 682                                               # where the storm is on the globe

def storm(j, grow):                                             # the clouds round it, drawn larger towards its middle
    a = flat(j); y, x = np.mgrid[0:N, 0:N].astype(np.float32); dx, dy = x - CX, y - CY
    t = np.clip(np.hypot(dx / 430, dy / 290), 0, 1); f = 1 / grow + (1 - 1 / grow) * t * t * (3 - 2 * t)
    return pic(np.dstack([map_coordinates(a[..., i], [CY + dy * f, CX + dx * f], order=3, mode='nearest') for i in range(4)]))

def eye(wide, clear, up=0):                                     # glass in the deep orange of the storm: the clouds show through, its edges catch the light
    g = flat(folder()).copy(); hi = np.clip((g[..., :3].max(-1, keepdims=True) - .93) / .07, 0, 1); lum = g[..., :3].mean(-1, keepdims=True)
    g[..., :3] = np.clip(lum * np.array([1.22, .60, .27]), 0, 1) * (1 - hi * .75) + hi * .75 * np.array([1, .90, .76])
    g[..., 3:] *= np.clip(clear + .35 * hi + .30 * np.clip(.42 - lum, 0, 1), 0, 1)
    n = round(N * wide / 560); o = Image.new('RGBA', (N, N)); o.paste(size(pic(g), n), (CX - n // 2, CY - n // 2 - round(18 * wide / 560) - up)); return o

def both():                                                     # the logo, and its plainer form for 32 pixels and less
    j = logo.globe(1024, ss=2); return put(storm(j, 3.5), eye(290, .58), .45, (4, 7)), put(storm(j, 3.5), eye(430, .86, 40), .6)
