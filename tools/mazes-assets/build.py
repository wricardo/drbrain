"""Build the Mazes 3D tile kit from primitives.

    blender --background --factory-startup --python-exit-code 1 --python tools/mazes-assets/build.py

Every piece is one mesh centred on its tile, using one shared vertex-coloured material, so the web
renderer can instance it. 1 tile = 4 m. Blender axes: +X east, +Y north, +Z up; the miner faces north.
"""

import os
import sys

from mathutils import Vector

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, ".."))
from asset_kit import (  # noqa: E402
    WHITE,
    Piece,
    bounds_check,
    cookie,
    dart,
    digit,
    door_closed,
    door_open,
    export_kit,
    floor,
    key_piece,
    ring_piece,
    trail_disc,
)

DEFAULT_OUT = os.path.join(HERE, "../../web/src/lib/mazes/scene/mazes-kit.glb")

FLOOR_A = 0xCBB8EE
FLOOR_B = 0xBFA9E8
START = 0xF59E0B
UP = 0x22C55E
UP_LIGHT = 0x4ADE80
DOWN = 0xB23A31
DOWN_LIGHT = 0xE06A60
MINER = 0x5537C1
MINER_TOP = 0x7E5FE0
TRAIL = 0xFFAD43
BUMP = 0xB23A31


def start():
    """A golden start ring with a low centre stud."""
    piece = Piece("Start", 120)
    piece.ring(1.15, 0.82, 0.03, START, sides=24)
    piece.stack(0, 0, [(0.34, 0.03), (0.34, 0.14)], START, sides=8)
    return piece


def stairs(name, points, side, top, cap=80):
    piece = Piece(name, cap)
    p_big = [(x * 1.5, y * 1.5) for x, y in points]
    p_small = [(x * 1.0, y * 1.0) for x, y in points]
    piece.prism([Vector((x, y, 0.02)) for x, y in p_big], [Vector((x, y, 0.12)) for x, y in p_big], side, side)
    piece.prism([Vector((x, y, 0.12)) for x, y in p_small], [Vector((x, y, 0.4)) for x, y in p_small], top)
    return piece


def portal(number):
    """Hole and ring in white (tinted per portal digit) with a white seven-segment digit."""
    piece = Piece(f"Portal_{number}", 160)
    piece.stack(0, 0, [(1.18, 0.02), (1.18, 0.05)], 0x1F2233, sides=24)
    piece.ring(1.48, 1.18, 0.07, WHITE, sides=24)
    digit(piece, number, 0.08, WHITE)
    return piece


def pieces():
    # Arrowhead triangles: north is +Y, so "up" points at +Y.
    up = [(0, 1.1), (1.0, -0.75), (-1.0, -0.75)]
    down = [(0, -1.1), (1.0, 0.75), (-1.0, 0.75)]
    return [
        floor("Floor_A", FLOOR_A),
        floor("Floor_B", FLOOR_B),
        start(),
        cookie("Finish", 1.15),
        stairs("StairsUp", up, 0x178A41, UP),
        stairs("StairsDown", down, 0x8E2A24, DOWN_LIGHT),
        *[portal(n) for n in range(1, 10)],
        key_piece(),
        door_closed(),
        door_open(),
        trail_disc("Trail", TRAIL),
        dart("Miner", MINER, MINER_TOP, cap=160),
        ring_piece("Ring", 1.7, 1.4, 0.07, BUMP),
    ]


def check(obj, piece):
    return bounds_check(obj, piece, max_height=2.0, within=True)


def main():
    args = sys.argv[sys.argv.index("--") + 1:] if "--" in sys.argv else []
    export_kit(pieces(), os.path.abspath(args[0] if args else DEFAULT_OUT), check)


if __name__ == "__main__":
    main()
