#!/usr/bin/env python3
"""Draws the Linux menu's symbolic icons into cmd/tainer-menu/assets/icons.

Original drawings in the visual language of the Mac menu's icons: a 16px
grid, 1.5px lines with round ends. GTK recolours a symbolic icon by forcing
the fill of every shape, so lines are drawn as filled geometry (capsules,
rings, arc bands), never as strokes. #777 is a placeholder GTK replaces.

Usage: scripts/menu-icons.py   (run from the module root)
"""
import math
import os

OUT = "cmd/tainer-menu/assets/icons"
W = 1.5  # line weight
R = W / 2
INK = "#777"


def f(v):
    s = f"{v:.3f}".rstrip("0").rstrip(".")
    return "0" if s == "-0" else s


def pt(p):
    return f"{f(p[0])} {f(p[1])}"


def capsule(a, b, w=W):
    """A line from a to b with round ends."""
    r = w / 2
    dx, dy = b[0] - a[0], b[1] - a[1]
    n = math.hypot(dx, dy)
    if n == 0:
        return dot(a, r)
    nx, ny = -dy / n * r, dx / n * r
    p1 = (a[0] + nx, a[1] + ny)
    p2 = (b[0] + nx, b[1] + ny)
    p3 = (b[0] - nx, b[1] - ny)
    p4 = (a[0] - nx, a[1] - ny)
    return (f'<path d="M{pt(p1)}L{pt(p2)}A{f(r)} {f(r)} 0 0 0 {pt(p3)}'
            f'L{pt(p4)}A{f(r)} {f(r)} 0 0 0 {pt(p1)}Z"/>')


def polyline(points, closed=False, w=W):
    pts = list(points) + ([points[0]] if closed else [])
    return "".join(capsule(pts[i], pts[i + 1], w) for i in range(len(pts) - 1))


def dot(c, r):
    return f'<circle cx="{f(c[0])}" cy="{f(c[1])}" r="{f(r)}"/>'


def ring(c, r, w=W):
    """A circle outline of radius r (centre of the line)."""
    ro, ri = r + w / 2, r - w / 2
    cx, cy = c
    return (f'<path fill-rule="evenodd" d="M{f(cx - ro)} {f(cy)}'
            f'A{f(ro)} {f(ro)} 0 1 0 {f(cx + ro)} {f(cy)}A{f(ro)} {f(ro)} 0 1 0 {f(cx - ro)} {f(cy)}Z'
            f'M{f(cx - ri)} {f(cy)}A{f(ri)} {f(ri)} 0 1 0 {f(cx + ri)} {f(cy)}'
            f'A{f(ri)} {f(ri)} 0 1 0 {f(cx - ri)} {f(cy)}Z"/>')


def polar(c, r, deg):
    t = math.radians(deg)
    return (c[0] + r * math.cos(t), c[1] + r * math.sin(t))


def arc(c, r, a0, a1, w=W, caps=True):
    """An arc band from a0 to a1 degrees, clockwise on screen (y down)."""
    ro, ri = r + w / 2, r - w / 2
    large = 1 if (a1 - a0) % 360 > 180 else 0
    o0, o1 = polar(c, ro, a0), polar(c, ro, a1)
    i1, i0 = polar(c, ri, a1), polar(c, ri, a0)
    d = (f'<path d="M{pt(o0)}A{f(ro)} {f(ro)} 0 {large} 1 {pt(o1)}'
         f'L{pt(i1)}A{f(ri)} {f(ri)} 0 {large} 0 {pt(i0)}Z"/>')
    if caps:
        d += dot(polar(c, r, a0), w / 2) + dot(polar(c, r, a1), w / 2)
    return d


def head(c, r, deg, size=2.6):
    """A filled arrowhead at the arc point deg, pointing clockwise."""
    p = polar(c, r, deg)
    t = math.radians(deg)
    tx, ty = -math.sin(t), math.cos(t)  # clockwise tangent
    nx, ny = math.cos(t), math.sin(t)   # outward normal
    tip = (p[0] + tx * size, p[1] + ty * size)
    b1 = (p[0] + nx * size * 0.95 - tx * size * 0.35, p[1] + ny * size * 0.95 - ty * size * 0.35)
    b2 = (p[0] - nx * size * 0.95 - tx * size * 0.35, p[1] - ny * size * 0.95 - ty * size * 0.35)
    return f'<path d="M{pt(tip)}L{pt(b1)}L{pt(b2)}Z"/>'


def rrect_outline(x, y, w, h, rx, lw=W):
    """A rounded rectangle outline; x, y, w, h are the line's centre."""
    o = lw / 2
    return (f'<path fill-rule="evenodd" d="{rrect_path(x - o, y - o, w + lw, h + lw, rx + o)}'
            f'{rrect_path(x + o, y + o, w - lw, h - lw, max(rx - o, 0))}"/>')


def rrect_path(x, y, w, h, r):
    return (f"M{f(x + r)} {f(y)}H{f(x + w - r)}A{f(r)} {f(r)} 0 0 1 {f(x + w)} {f(y + r)}"
            f"V{f(y + h - r)}A{f(r)} {f(r)} 0 0 1 {f(x + w - r)} {f(y + h)}"
            f"H{f(x + r)}A{f(r)} {f(r)} 0 0 1 {f(x)} {f(y + h - r)}"
            f"V{f(y + r)}A{f(r)} {f(r)} 0 0 1 {f(x + r)} {f(y)}Z")


def line_x(p1, d1, p2, d2):
    """Where the lines p1 + s*d1 and p2 + t*d2 cross."""
    den = d1[0] * d2[1] - d1[1] * d2[0]
    s = ((p2[0] - p1[0]) * d2[1] - (p2[1] - p1[1]) * d2[0]) / den
    return (p1[0] + s * d1[0], p1[1] + s * d1[1])


# The box: an isometric hexagon, its top face meeting the sides at C.
BOX_T, BOX_R, BOX_RB, BOX_B, BOX_LB, BOX_L = (8, 1.6), (14, 4.6), (14, 11.4), (8, 14.4), (2, 11.4), (2, 4.6)
BOX_C = (8, 7.6)
TAPE = ((5, 3.1), (11, 6.1))


def box_gaps(h=0.6):
    """The Y where the box's faces meet, as one polygon (cut from the fill)."""
    c = BOX_C
    arms = [(BOX_L[0] - c[0], BOX_L[1] - c[1]), (BOX_R[0] - c[0], BOX_R[1] - c[1]), (BOX_B[0] - c[0], BOX_B[1] - c[1])]
    out = []
    for i in range(3):
        a, b = arms[i], arms[(i + 1) % 3]
        la, lb = math.hypot(*a), math.hypot(*b)
        ua, ub = (a[0] / la, a[1] / la), (b[0] / lb, b[1] / lb)
        # side of arm a facing arm b, and side of arm b facing arm a
        na = (-ua[1], ua[0])
        if na[0] * ub[0] + na[1] * ub[1] < 0:
            na = (-na[0], -na[1])
        nb = (-ub[1], ub[0])
        if nb[0] * ua[0] + nb[1] * ua[1] < 0:
            nb = (-nb[0], -nb[1])
        pa = (c[0] + na[0] * h, c[1] + na[1] * h)
        pb = (c[0] + nb[0] * h, c[1] + nb[1] * h)
        x = line_x(pa, ua, pb, ub)
        # each arm stops at its vertex, where the outline covers the cut
        out.append((pa[0] + a[0], pa[1] + a[1]))
        out.append(x)
        out.append((pb[0] + b[0], pb[1] + b[1]))
    return out


def quad(a, b, h):
    dx, dy = b[0] - a[0], b[1] - a[1]
    n = math.hypot(dx, dy)
    nx, ny = -dy / n * h, dx / n * h
    return [(a[0] + nx, a[1] + ny), (b[0] + nx, b[1] + ny), (b[0] - nx, b[1] - ny), (a[0] - nx, a[1] - ny)]


def poly_path(points):
    return "M" + "L".join(pt(p) for p in points) + "Z"


def pod_ready():
    hexagon = [BOX_T, BOX_R, BOX_RB, BOX_B, BOX_LB, BOX_L]
    tape = quad(TAPE[0], (9.7, 5.45), 0.6)
    return (f'<path fill-rule="evenodd" d="{poly_path(hexagon)}{poly_path(box_gaps())}{poly_path(tape)}"/>'
            + polyline(hexagon, closed=True))


ICONS = {
    "tm-open-symbolic": capsule((4.25, 11.75), (11.5, 4.5)) + polyline([(5.5, 4.5), (11.5, 4.5), (11.5, 10.5)]),
    "tm-restart-symbolic": arc((8, 8.6), 5.4, -45, 258) + head((8, 8.6), 5.4, 260),
    "tm-stop-symbolic": f'<rect x="3" y="3" width="10" height="10" rx="2.2"/>',
    "tm-start-symbolic": '<path d="M4.6 3.4Q4.6 2.4 5.5 2.9L12.9 7.2Q13.8 8 12.9 8.8L5.5 13.1Q4.6 13.6 4.6 12.6Z"/>',
    "tm-manage-symbolic": (
        capsule((1.75, 4), (8, 4)) + capsule((12, 4), (14.25, 4)) + ring((10, 4), 1.6)
        + capsule((1.75, 8), (4, 8)) + capsule((8, 8), (14.25, 8)) + ring((6, 8), 1.6)
        + capsule((1.75, 12), (9, 12)) + capsule((13, 12), (14.25, 12)) + ring((11, 12), 1.6)),
    "tm-pod-symbolic": (polyline([BOX_T, BOX_R, BOX_RB, BOX_B, BOX_LB, BOX_L], closed=True)
                        + polyline([BOX_L, BOX_C, BOX_R]) + capsule(BOX_C, BOX_B) + capsule(*TAPE)),
    "tm-pod-ready-symbolic": pod_ready(),
    "tm-dashboard-symbolic": "".join(rrect_outline(x, y, 4.5, 4.5, 1.2) for x in (2.25, 9.25) for y in (2.25, 9.25)),
    "tm-new-pod-symbolic": ring((8, 8), 6) + capsule((8, 5), (8, 11)) + capsule((5, 8), (11, 8)),
    "tm-folder-symbolic": (polyline([(1.75, 4), (1.75, 12.25), (14.25, 12.25), (14.25, 5.75), (7.6, 5.75),
                                     (6.2, 3.5), (2.25, 3.5)], closed=True)
                           + capsule((1.75, 7.4), (14.25, 7.4))),
    "tm-pulse-symbolic": polyline([(1.25, 8.5), (4.25, 8.5), (5.75, 4.5), (8.25, 12.5), (10, 6.5), (11.25, 8.5), (14.75, 8.5)]),
    "tm-check-symbolic": ring((8, 8), 6) + polyline([(5.1, 8.2), (7.2, 10.3), (10.9, 5.9)]),
    "tm-warning-symbolic": (polyline([(8, 1.9), (14.7, 13.6), (1.3, 13.6)], closed=True)
                            + capsule((8, 6.2), (8, 9.4)) + dot((8, 11.5), 0.95)),
    "tm-quit-symbolic": arc((8, 8.75), 5.5, -55, 235) + capsule((8, 1.75), (8, 7.75)),
    "tm-sync-symbolic": (arc((8, 8), 5.4, 195, 320, caps=False) + head((8, 8), 5.4, 322)
                         + arc((8, 8), 5.4, 15, 140, caps=False) + head((8, 8), 5.4, 142)
                         + dot(polar((8, 8), 5.4, 195), R) + dot(polar((8, 8), 5.4, 15), R)),
    "tm-download-symbolic": ring((8, 8), 6) + capsule((8, 4.75), (8, 10.75)) + polyline([(5.4, 8.4), (8, 11), (10.6, 8.4)]),
    "tm-cancel-symbolic": capsule((4, 4), (12, 12)) + capsule((12, 4), (4, 12)),
}


def main():
    os.makedirs(OUT, exist_ok=True)
    for name in os.listdir(OUT):
        if name.endswith(".svg") and name[:-4] not in ICONS:
            os.remove(os.path.join(OUT, name))
    for name, body in ICONS.items():
        with open(os.path.join(OUT, name + ".svg"), "w") as fh:
            fh.write(f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">'
                     f'<g fill="{INK}">{body}</g></svg>\n')


if __name__ == "__main__":
    main()
