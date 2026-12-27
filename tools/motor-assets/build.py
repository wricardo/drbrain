"""Build the Motor Programming 3D tile kit from primitives.

    blender --background --factory-startup --python-exit-code 1 --python tools/motor-assets/build.py

Every piece is one mesh centred on its tile, using one shared vertex-coloured material, so the web
renderer can instance it. 1 tile = 4 m. Blender axes: +X east, +Y north, +Z up; the robot faces north.
"""

import os
import sys

from mathutils import Vector

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, ".."))
from asset_kit import (  # noqa: E402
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

DEFAULT_OUT = os.path.join(HERE, "../../web/src/lib/motor/scene/motor-kit.glb")

FLOOR_A = 0xE3F2EB
FLOOR_B = 0xCFE6DC
ROCK = 0x5F6F69
ROCK_SHINE = 0x93A39D
ROCK_BASE = 0x4C5B56
CONVEYOR = 0x0D9488
CONVEYOR_PLATE = 0x9ED8CC
MIRROR = 0xC2410C
MIRROR_TOP = 0xE8792F
MIRROR_PLATE = 0xF2C9A0
PORTAL = 0x65A30D
PORTAL_HOLE = 0x1D2E0F
ROBOT = 0x14634F
ROBOT_TOP = 0x2B8A70
TRAIL = 0x2F8A72
BUMP = 0xE11D48


def rock():
    """A grey-green rock block: dark foot, body, pale top."""
    piece = Piece("Rock", 70)
    piece.box(0, 0, 0, 3.7, 3.7, 0.25, ROCK_BASE)
    piece.box(0, 0, 0.25, 3.3, 3.3, 0.9, ROCK)
    piece.box(0, 0, 1.15, 2.6, 2.6, 0.12, ROCK_SHINE)
    return piece


def conveyor():
    """Plate with a chevron arrow pointing north; the renderer rotates it per direction."""
    piece = Piece("Conveyor", 90)
    piece.box(0, 0, 0.01, 3.4, 3.4, 0.05, CONVEYOR_PLATE)
    piece.bar(0, -0.9, 0, 0.85, 0.24, 0.06, 0.08, CONVEYOR)
    piece.bar(0, 0.9, -0.72, 0.22, 0.3, 0.06, 0.08, CONVEYOR)
    piece.bar(0, 0.9, 0.72, 0.22, 0.3, 0.06, 0.08, CONVEYOR)
    return piece


def mirror():
    """A slanted '/', from south-west to north-east; a backslash is the same piece turned 90 degrees."""
    piece = Piece("Mirror", 90)
    piece.box(0, 0, 0.01, 3.2, 3.2, 0.04, MIRROR_PLATE)
    piece.bar(-1.3, -1.3, 1.3, 1.3, 0.42, 0.05, 0.75, MIRROR, MIRROR_TOP)
    for x, y in ((-1.3, -1.3), (1.3, 1.3)):
        piece.box(x, y, 0.05, 0.55, 0.55, 0.18, MIRROR)
    return piece


def portal(number):
    """Dark hole with a lime ring and a lime seven-segment digit naming its pair."""
    piece = Piece(f"Portal_{number}", 160)
    piece.stack(0, 0, [(1.18, 0.02), (1.18, 0.05)], PORTAL_HOLE, sides=24)
    piece.ring(1.48, 1.18, 0.07, PORTAL, sides=24)
    digit(piece, number, 0.08, PORTAL)
    return piece


def pieces():
    return [
        floor("Floor_A", FLOOR_A),
        floor("Floor_B", FLOOR_B),
        rock(),
        conveyor(),
        mirror(),
        *[portal(n) for n in range(1, 10)],
        key_piece(),
        door_closed(),
        door_open(),
        cookie("Treat", 0.95, cap=220),
        trail_disc("Trail", TRAIL),
        dart("Robot", ROBOT, ROBOT_TOP, cap=160),
        ring_piece("Ring", 1.7, 1.4, 0.07, BUMP),
    ]


def check(obj, piece):
    return bounds_check(obj, piece, max_height=2.0, within=True)


def main():
    args = sys.argv[sys.argv.index("--") + 1:] if "--" in sys.argv else []
    export_kit(pieces(), os.path.abspath(args[0] if args else DEFAULT_OUT), check)


if __name__ == "__main__":
    main()
