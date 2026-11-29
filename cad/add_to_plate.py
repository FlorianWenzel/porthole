"""Puts one more STL on the helm's print plate, in the free corner to the
right of the wheel and behind the bezel.

Run:  .venv/bin/python add_to_plate.py <file.stl> [tilt about x, default 150]
Writes out/plate_with_extra.stl
"""

import os
import sys

import numpy as np
import trimesh

HERE = os.path.dirname(os.path.abspath(__file__))
GAP = 5.0
# Usable area of the Mars 3 Pro's plate, less the margin the supports' pad needs.
PLATE_X, PLATE_Y = 143.43 - 7.6, 89.6 - 7.6


def main():
    import helm

    extra = trimesh.load(sys.argv[1])
    tilt = float(sys.argv[2]) if len(sys.argv) > 2 else 150.0
    extra.apply_transform(trimesh.transformations.rotation_matrix(np.radians(tilt), [1, 0, 0]))

    parts = {name: helm.to_trimesh(part) for name, part in helm.plate_parts().items()}
    pieces = list(parts.values())
    plate = trimesh.util.concatenate(pieces)
    x = parts["wheel"].bounds[1][0] + GAP
    y = parts["bezel"].bounds[1][1] + GAP
    extra.apply_translation([x - extra.bounds[0][0], y - extra.bounds[0][1], -extra.bounds[0][2]])

    for piece in pieces:
        lo, hi = piece.bounds
        apart = np.any((extra.bounds[0] >= hi + GAP - 0.01) | (extra.bounds[1] <= lo - GAP + 0.01))
        assert apart, "the extra part is too close to another part"
    both = trimesh.util.concatenate([plate, extra])
    size = both.bounds[1] - both.bounds[0]
    assert size[0] <= PLATE_X and size[1] <= PLATE_Y, f"does not fit the plate: {size[0]:.1f} x {size[1]:.1f} mm"
    both.export(os.path.join(HERE, "out", "plate_with_extra.stl"))
    print(f"plate with extra part: {size[0]:.1f} x {size[1]:.1f} x {size[2]:.1f} mm "
          f"(room: {PLATE_X:.1f} x {PLATE_Y:.1f})")


if __name__ == "__main__":
    main()
