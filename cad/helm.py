"""A desk stand shaped like a ship's helm (seven spokes, as in the Kubernetes
logo) with a round 1.28" display in its hub. The wheel spins by hand round
the hub; the display stays put.

Run:  .venv/bin/python helm.py
Writes STL files and preview images to ./out

All dimensions are millimetres. Looking at the front: x is to the right,
y is up, z points towards you. The display's centre is the origin.

Four parts:
  stand   the housing behind the wheel (display wiring and an ESP32-C3
          SuperMini), which is also the foot and leans back, with the round
          hub the wheel turns on sticking out of its front (z = 0)
  wheel   rim, spokes and knobs, pushed onto the hub from the front
  bezel   a ring glued onto the front of the hub; it keeps the wheel on
  cover   closes the back of the housing
"""

import os

import numpy as np
import trimesh
from manifold3d import CrossSection, JoinType, Manifold, set_circular_segments

set_circular_segments(96)

# --------------------------------------------------------------------------
# Parameters
# --------------------------------------------------------------------------

# Display (GC9A01 module, same numbers as measured for the robot's eyes).
DISPLAY_GLASS_D = 35.0
DISPLAY_BOARD_D = 38.0
DISPLAY_T = 3.0  # glass and board together
DISPLAY_BOARD_T = 1.6
DISPLAY_BACK = 1.0  # parts sticking out of the back of the board
DISPLAY_TAB_LEN = 10.0  # how far the tab with the pins sticks out below the board
DISPLAY_TAB_W = 30.0
DISPLAY_HOLE_SPACING = 25.0  # between the two mounting holes in the tab
DISPLAY_HOLE_DOWN = 20.5  # hole centres below the display's centre
DISPLAY_PEG_D = 1.5
DISPLAY_PLUG_DEPTH = 20.0  # room plugged-in wires need behind the tab
DISPLAY_WINDOW_D = 33.0  # the lit area is 32.4 across
DISPLAY_FIT = 0.3
DISPLAY_GLASS_T = DISPLAY_T - DISPLAY_BOARD_T

# Hub: the tube the wheel turns on. The display sits behind it, because its
# tab with the pins is wider than the hub and must stay clear of the wheel.
HUB_R = 24.0
HUB_LEN = 5.6  # how far the hub sticks out of the housing
NECK_R = 22.5  # the front of the hub is thinner; the bezel sits on it
BEZEL_T = 2.0
BEZEL_R = 27.5
BEZEL_FIT = 0.15  # gap between bezel and neck (glued)
WINDOW_FRONT_R = 20.0  # the window widens towards the front

# Wheel.
SPOKES = 7
WHEEL_T = 5.0
SPIN_GAP = 0.3  # clearance round the hub, and at the wheel's front and back
WHEEL_HUB_R = 30.5  # outside of the wheel's inner ring
RIM_R_IN = 36.0
RIM_R_OUT = 41.5
SPOKE_W = 6.5
KNOB_AT = 48.0  # centre of the knob on the end of each spoke
KNOB_R = 4.5
EDGE = 0.8  # bevel on the wheel's front edges

# Housing behind the wheel.
INNER_FACE = -2.5  # z of the surface the display's board lies against
HOUSING_HALF_W = 18.0
HOUSING_BACK = -28.0  # z of its open back
WALL = 2.0
LEAN = 10.0  # degrees the helm leans back
DESK_Y = -54.0  # where the desk meets the front of the housing
FOOT_HALF_W = 30.0  # the foot is wider than the housing, against tipping sideways
FOOT_T = 3.0

# ESP32-C3 SuperMini, lying flat at the bottom, its USB socket at the back.
ESP_L = 22.5
ESP_W = 18.0
ESP_BOARD_T = 1.2
ESP_Y = -44.5  # underside of the board
USB_W = 13.0  # opening for the USB-C plug
USB_H = 8.2
USB_UP = 1.6  # centre of the USB socket above the top of the board

# Back cover.
COVER_T = 2.0
LIP_H = 4.0
LIP_T = 1.6
LIP_FIT = 0.2

OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "out")

WHEEL_Z0 = SPIN_GAP  # back of the wheel
WHEEL_Z1 = SPIN_GAP + WHEEL_T  # front of the wheel
BEZEL_Z0 = HUB_LEN - BEZEL_T  # the bezel sits in a recess in the wheel's front

# --------------------------------------------------------------------------
# Helpers
# --------------------------------------------------------------------------


def circle(r, x=0.0, y=0.0):
    return CrossSection.circle(r).translate([x, y])


def rect(x0, x1, y0, y1):
    return CrossSection.square([x1 - x0, y1 - y0]).translate([x0, y0])


def box(x0, x1, y0, y1, z0, z1):
    return Manifold.cube([x1 - x0, y1 - y0, z1 - z0]).translate([x0, y0, z0])


def cyl(r, z0, z1, x=0.0, y=0.0):
    return Manifold.cylinder(z1 - z0, r).translate([x, y, z0])


def prism(section, z0, z1):
    return Manifold.extrude(section, z1 - z0).translate([0, 0, z0])


def above_desk(raise_by=0.0):
    """Everything above the desk (a slanted plane, as the helm leans back),
    or above a plane `raise_by` higher."""
    slab = box(-200, 200, 0, 400, -200, 200).rotate([LEAN, 0, 0])
    return slab.translate([0, DESK_Y + raise_by, 0])


def desk_y(z):
    """Height of the desk under a point at depth z."""
    return DESK_Y - z * np.tan(np.radians(LEAN))


def bevel(outline, z0, z1, steps=4):
    """The outline narrowing by EDGE from z0 to z1, in small steps."""
    part = Manifold()
    for i in range(steps):
        inset = EDGE * (i + 1) / steps
        za = z0 + (z1 - z0) * i / steps
        zb = z0 + (z1 - z0) * (i + 1) / steps
        part += prism(outline.offset(-inset, JoinType.Round), za - 0.001, zb)
    return part


# --------------------------------------------------------------------------
# Parts
# --------------------------------------------------------------------------


def wheel_outline():
    shape = circle(WHEEL_HUB_R) + (circle(RIM_R_OUT) - circle(RIM_R_IN))
    spoke = rect(-SPOKE_W / 2, SPOKE_W / 2, WHEEL_HUB_R - 2, KNOB_AT) + circle(KNOB_R, 0, KNOB_AT)
    for i in range(SPOKES):  # the first spoke points straight up
        shape += spoke.rotate(i * 360 / SPOKES)
    # Round the inside corners where spokes meet hub and rim.
    return shape.offset(1.2, JoinType.Round).offset(-1.2, JoinType.Round)


def wheel():
    outline = wheel_outline()
    part = prism(outline, WHEEL_Z0, WHEEL_Z1 - EDGE) + bevel(outline, WHEEL_Z1 - EDGE, WHEEL_Z1)
    part -= cyl(HUB_R + SPIN_GAP, WHEEL_Z0 - 1, WHEEL_Z1 + 1)
    # Recess in the front for the bezel that keeps the wheel on.
    part -= cyl(BEZEL_R + SPIN_GAP, BEZEL_Z0 - SPIN_GAP, WHEEL_Z1 + 1)
    return part


def bezel():
    return cyl(BEZEL_R, BEZEL_Z0, HUB_LEN) - cyl(NECK_R + BEZEL_FIT, BEZEL_Z0 - 1, HUB_LEN + 1)


def housing_outline():
    return circle(HUB_R) + rect(-HOUSING_HALF_W, HOUSING_HALF_W, -90, 0)


def cavity_outline():
    board_r = DISPLAY_BOARD_D / 2 + DISPLAY_FIT
    half = HOUSING_HALF_W - WALL
    return circle(board_r) + rect(-half, half, -90, 0)


def stand():
    """The housing with the hub on its front."""
    part = prism(housing_outline(), HOUSING_BACK, 0)
    part += box(-FOOT_HALF_W, FOOT_HALF_W, -90, 0, HOUSING_BACK, 0) ^ (
        above_desk() - above_desk(FOOT_T)
    )
    part ^= above_desk()
    part += cyl(HUB_R, -0.01, BEZEL_Z0) + cyl(NECK_R, BEZEL_Z0 - 0.01, HUB_LEN)
    part -= prism(cavity_outline(), HOUSING_BACK - 1, INNER_FACE) ^ above_desk(WALL)

    # The display: a pocket for the glass, a window that widens towards the
    # front, and relief for the folded ribbon cable and solder joints on the
    # front of the tab.
    glass_front = INNER_FACE + DISPLAY_GLASS_T
    part -= cyl(DISPLAY_GLASS_D / 2 + DISPLAY_FIT, INNER_FACE - 1, glass_front)
    part -= Manifold.cylinder(
        HUB_LEN - glass_front + 0.2, DISPLAY_WINDOW_D / 2, WINDOW_FRONT_R
    ).translate([0, 0, glass_front - 0.1])
    part -= box(
        -DISPLAY_TAB_W / 2 - 0.5, DISPLAY_TAB_W / 2 + 0.5,
        -DISPLAY_BOARD_D / 2 - DISPLAY_TAB_LEN - 0.5, -10.0,
        INNER_FACE - 1, glass_front,
    )
    # Pegs for the two mounting holes in the tab: a pad and a pin.
    for side in (-1, 1):
        x, y = side * DISPLAY_HOLE_SPACING / 2, -DISPLAY_HOLE_DOWN
        part += cyl(1.9, INNER_FACE - 0.01, glass_front + 0.01, x, y)
        part += cyl(DISPLAY_PEG_D / 2, INNER_FACE - DISPLAY_BOARD_T - 1.2, INNER_FACE + 0.01, x, y)

    # The ESP32 lies on a shelf between two guides, pushed in from the back
    # against a stop. The shelf is narrow so solder joints along the board's
    # edges stay clear. Shelf and guides start clear of the cover's lip.
    z0 = HOUSING_BACK + LIP_H + 0.5
    z1 = HOUSING_BACK + 0.3 + ESP_L
    half = ESP_W / 2 + 0.2
    fittings = box(-5, 5, -90, ESP_Y, z0, z1)
    for side in (-1, 1):
        x0, x1 = sorted((side * half, side * (half + 1.5)))
        fittings += box(x0, x1, -90, ESP_Y + 2.5, z0, z1)
    fittings += box(-half - 1.5, half + 1.5, -90, ESP_Y + 2.5, z1, z1 + 1.5)
    part += fittings ^ above_desk(WALL - 0.01)
    return part


def cover():
    """Closes the back of the housing; the USB plug goes through it."""
    plate = prism(housing_outline(), HOUSING_BACK - COVER_T, HOUSING_BACK) ^ above_desk()
    inside = cavity_outline().offset(-LIP_FIT, JoinType.Round)
    lip = prism(inside, HOUSING_BACK - 0.01, HOUSING_BACK + LIP_H) - prism(
        inside.offset(-LIP_T, JoinType.Round), HOUSING_BACK - 1, HOUSING_BACK + LIP_H + 1
    )
    part = plate + (lip ^ above_desk(WALL + LIP_FIT))
    usb_y = ESP_Y + ESP_BOARD_T + USB_UP
    part -= box(
        -USB_W / 2, USB_W / 2, usb_y - USB_H / 2, usb_y + USB_H / 2,
        HOUSING_BACK - COVER_T - 1, HOUSING_BACK + LIP_H + 1,
    )
    return part


def plate_parts():
    """The parts as they are printed, standing steeply so the faces that
    show need no supports: stand, cover and bezel in front, the wheel behind."""
    def placed(part, tilt, x, y):
        part = part.rotate([tilt, 0, 0])
        lo = np.array(part.bounding_box()).reshape(2, 3)[0]
        return part.translate([x - lo[0], y - lo[1], -lo[2]])

    def far(part, axis):
        return np.array(part.bounding_box()).reshape(2, 3)[1][axis]

    gap = 5.0
    # The stand leans a little past upright, so its flat underside is not
    # parallel to the plate (a large flat layer would pull hard on its supports).
    s = placed(stand(), 100, 0, 0)
    c = placed(cover(), 100, far(s, 0) + gap, 0)
    b = placed(bezel(), 80, far(s, 0) + gap, far(c, 1) + gap)
    w = placed(wheel(), 80, 0, max(far(s, 1), far(b, 1)) + gap)
    return {"stand": s, "cover": c, "bezel": b, "wheel": w}


def plate():
    parts = plate_parts()
    return parts["stand"] + parts["cover"] + parts["bezel"] + parts["wheel"]


def display_mock(wires=True):
    back = INNER_FACE - DISPLAY_BOARD_T
    part = cyl(DISPLAY_GLASS_D / 2, INNER_FACE - 0.01, INNER_FACE + DISPLAY_GLASS_T)
    part += cyl(DISPLAY_BOARD_D / 2, back, INNER_FACE)
    tab_y0 = -DISPLAY_BOARD_D / 2 - DISPLAY_TAB_LEN
    part += box(-DISPLAY_TAB_W / 2, DISPLAY_TAB_W / 2, tab_y0, -DISPLAY_BOARD_D / 2 + 6, back, INNER_FACE)
    part += cyl(DISPLAY_BOARD_D / 2 - 6, back - DISPLAY_BACK, back + 0.01)
    for side in (-1, 1):
        part -= cyl(1.1, back - 2, INNER_FACE + 1, side * DISPLAY_HOLE_SPACING / 2, -DISPLAY_HOLE_DOWN)
    if wires:
        part += box(-9.5, 9.5, tab_y0 + 1, tab_y0 + 4, back - DISPLAY_PLUG_DEPTH, back)
    return part


def esp_mock():
    z0 = HOUSING_BACK + 0.3
    part = box(-ESP_W / 2, ESP_W / 2, ESP_Y, ESP_Y + ESP_BOARD_T, z0, z0 + ESP_L)
    top = ESP_Y + ESP_BOARD_T
    part += box(-4.5, 4.5, top, top + 3.2, z0 - 1.0, z0 + 6.5)  # USB socket
    part += box(-6, 6, top, top + 2.0, z0 + 8, z0 + ESP_L - 1)  # chip and aerial
    return part


# --------------------------------------------------------------------------
# Output
# --------------------------------------------------------------------------


def to_trimesh(m):
    mesh = m.to_mesh()
    return trimesh.Trimesh(
        vertices=np.asarray(mesh.vert_properties)[:, :3],
        faces=np.asarray(mesh.tri_verts),
        process=False,
    )


def render(parts, path, azimuth, elevation, size=900):
    """Tiny z-buffer renderer: parts is a list of (Manifold, rgb colour)."""
    np.seterr(all="ignore")
    az, el = np.radians(azimuth), np.radians(elevation)
    rot_y = np.array([[np.cos(az), 0, np.sin(az)], [0, 1, 0], [-np.sin(az), 0, np.cos(az)]])
    rot_x = np.array([[1, 0, 0], [0, np.cos(el), -np.sin(el)], [0, np.sin(el), np.cos(el)]])
    rot = rot_x @ rot_y
    meshes = [(to_trimesh(m), np.array(c, dtype=float)) for m, c in parts]
    all_v = np.vstack([t.vertices @ rot.T for t, _ in meshes])
    lo, hi = all_v.min(0), all_v.max(0)
    scale = (size - 40) / max(hi[0] - lo[0], hi[1] - lo[1])
    image = np.full((size, size, 3), 255, dtype=np.uint8)
    zbuf = np.full((size, size), -np.inf)
    light = np.array([0.35, 0.5, 0.8])
    light /= np.linalg.norm(light)
    for t, colour in meshes:
        v = t.vertices @ rot.T
        px = (v[:, 0] - (lo[0] + hi[0]) / 2) * scale + size / 2
        py = size / 2 - (v[:, 1] - (lo[1] + hi[1]) / 2) * scale
        tri = v[t.faces]
        normals = np.cross(tri[:, 1] - tri[:, 0], tri[:, 2] - tri[:, 0])
        lengths = np.linalg.norm(normals, axis=1)
        for f, face in enumerate(t.faces):
            if lengths[f] == 0 or normals[f, 2] <= 0:
                continue
            xs, ys, zs = px[face], py[face], v[face, 2]
            x0, x1 = int(max(xs.min(), 0)), int(min(xs.max() + 1, size - 1))
            y0, y1 = int(max(ys.min(), 0)), int(min(ys.max() + 1, size - 1))
            if x1 < x0 or y1 < y0:
                continue
            gx, gy = np.meshgrid(np.arange(x0, x1 + 1), np.arange(y0, y1 + 1))
            det = (ys[1] - ys[2]) * (xs[0] - xs[2]) + (xs[2] - xs[1]) * (ys[0] - ys[2])
            if abs(det) < 1e-12:
                continue
            a = ((ys[1] - ys[2]) * (gx - xs[2]) + (xs[2] - xs[1]) * (gy - ys[2])) / det
            b = ((ys[2] - ys[0]) * (gx - xs[2]) + (xs[0] - xs[2]) * (gy - ys[2])) / det
            c = 1 - a - b
            depth = a * zs[0] + b * zs[1] + c * zs[2]
            region = zbuf[y0 : y1 + 1, x0 : x1 + 1]
            mask = (a >= -1e-6) & (b >= -1e-6) & (c >= -1e-6) & (depth > region)
            if not mask.any():
                continue
            shade = 0.35 + 0.65 * max(normals[f] @ light / lengths[f], 0)
            region[mask] = depth[mask]
            image[y0 : y1 + 1, x0 : x1 + 1][mask] = np.clip(colour * shade, 0, 255)
    from matplotlib import image as mpimg

    mpimg.imsave(path, image)


def check(parts, display, esp):
    """Stops if parts collide, the wheel can't turn, or the helm would tip over."""
    stand_part, wheel_part, bezel_part, cover_part = (
        parts["stand"], parts["wheel"], parts["bezel"], parts["cover"]
    )
    pairs = [
        ("display and stand", display, stand_part),
        ("ESP32 and stand", esp, stand_part),
        ("cover and stand", cover_part, stand_part),
        ("ESP32 and cover", esp, cover_part),
        ("ESP32 and display wires", esp, display),
        ("display wires and cover", display, cover_part),
        ("bezel and stand", bezel_part, stand_part),
    ]
    # The wheel must clear everything, whichever way it is turned.
    for step in range(0, 52, 4):
        turned = wheel_part.rotate([0, 0, step])
        for name, other in [("stand", stand_part), ("bezel", bezel_part), ("display", display)]:
            pairs.append((f"wheel (turned {step}°) and {name}", turned, other))
        below = (turned - above_desk(0.5)).volume()
        assert below < 0.01, f"the wheel (turned {step}°) touches the desk"
    for name, a, b in pairs:
        overlap = (a ^ b).volume()
        assert overlap < 0.5, f"{name} overlap by {overlap:.1f} mm³"

    # Standing on the desk, the centre of mass must be well inside the
    # footprint, front to back. Along the desk: s = z cos - y sin.
    lean = np.radians(LEAN)
    along = lambda y, z: z * np.cos(lean) - y * np.sin(lean)
    mesh = to_trimesh(stand_part + wheel_part + bezel_part + cover_part)
    centre = mesh.center_mass
    s = along(centre[1], centre[2])
    front = along(desk_y(0), 0)
    back = along(desk_y(HOUSING_BACK - COVER_T), HOUSING_BACK - COVER_T)
    print(f"balance: centre of mass {front - s:.1f} mm behind the front edge of the foot, "
          f"{s - back:.1f} mm in front of the back edge")
    assert s - back > 6 and front - s > 6, "the helm would tip over"


def main():
    os.makedirs(OUT, exist_ok=True)
    parts = {"stand": stand(), "wheel": wheel(), "bezel": bezel(), "cover": cover()}
    display, esp = display_mock(), esp_mock()
    check(parts, display, esp)

    for name, part in [*parts.items(), ("plate", plate())]:
        to_trimesh(part).export(os.path.join(OUT, f"{name}.stl"))
        lo, hi = np.array(part.bounding_box()).reshape(2, 3)
        print(f"{name}: {' x '.join(f'{s:.1f}' for s in hi - lo)} mm, {part.volume() / 1000:.1f} ml")

    blue, white, dark, green = (50, 108, 229), (240, 240, 240), (25, 25, 30), (40, 120, 70)
    upright = lambda part: part.rotate([-LEAN, 0, 0])
    scene = [
        (upright(parts["stand"]), blue),
        (upright(parts["cover"]), blue),
        (upright(parts["wheel"]), white),
        (upright(parts["bezel"]), white),
        (upright(display_mock(False)), dark),
    ]
    render(scene, os.path.join(OUT, "preview_front.png"), 0, 0)
    render(scene, os.path.join(OUT, "preview_angle.png"), -30, 15)
    render(scene, os.path.join(OUT, "preview_side.png"), -90, 0)
    render(scene, os.path.join(OUT, "preview_back.png"), 150, 15)
    inside = [(upright(parts["stand"]), blue), (upright(display), dark), (upright(esp), green)]
    render(inside, os.path.join(OUT, "preview_inside.png"), 160, 20)
    render([(plate(), blue)], os.path.join(OUT, "preview_plate.png"), -25, 35)


if __name__ == "__main__":
    main()
