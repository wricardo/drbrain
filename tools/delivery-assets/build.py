"""Build the Delivery 3D city kit from primitives.

    blender --background --factory-startup --python-exit-code 1 --python tools/delivery-assets/build.py

Every piece is one mesh centred on its tile, using one shared vertex-coloured material, so the web
renderer can instance it. 1 tile = 4 m. Blender axes: +X east, +Y north, +Z up; vehicles face north.
The renderer places pieces flat at z=0 (the Blender mesh is re-oriented by the glTF exporter).
"""

import os
import sys

from mathutils import Vector

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, ".."))
from asset_kit import (  # noqa: E402
    BASE,
    HALF,
    Piece,
    bounds_check,
    export_kit,
)

DEFAULT_OUT = os.path.join(HERE, "../../web/src/lib/delivery/scene/delivery-kit.glb")

# Terrain palette, close to the 2D map tokens and the Pixi terrain sheet.
ROAD = 0xE1E8F0
MARK = 0xF7FAFC
LANE = 0x73CEC7
LANE_MARK = 0xEEFBF9
GROUND = 0xEBD3A2
GROUND_DOT = 0xD5B77C
WATER = 0x57B4E7
WATER_LIGHT = 0x9EDDF7
PAVEMENT = 0xCFDAE8
WINDOW = 0x49618F
ROOF_DETAIL = 0x9EB1CD

DEPOT = 0x2F6FE0
DEPOT_ROOF = 0x1D4CB4
DEPOT_PAD = 0xD5E3FB
CHARGER = 0x0E98AE
CHARGER_PAD = 0xD2F1F7
CHARGER_GLOW = 0x67E8F9
CHARGER_LIGHT = 0xE0FBFF
KITCHEN = 0xF1B544
KITCHEN_ROOF = 0xD98A1F
KITCHEN_PAD = 0xF7EACD
AWNING_RED = 0xD3382F
AWNING_WHITE = 0xFBF7EF
HOUSE_WAIT_PAD = 0xEFE9FA
HOUSE_WAIT_WALL = 0xE5DDF7
HOUSE_WAIT_ROOF = 0x7C3AED
HOUSE_WAIT_DOOR = 0x5B21B6
HOUSE_WAIT_LIGHT = 0xFDE68A
HOUSE_IDLE_PAD = 0xE7E4EE
HOUSE_IDLE_WALL = 0xD5CFE2
HOUSE_IDLE_ROOF = 0xB4ABC9
HOUSE_IDLE_DOOR = 0x8E86A3
HOUSE_IDLE_WINDOW = 0x8F87A3
WORKS_YELLOW = 0xF5C211
WORKS_DARK = 0x2B2B2B
CONE = 0xF97316
CONE_WHITE = 0xF8FAFC

VAN_BODY = 0xC64B45
VAN_ROOF = 0xE27A72
TRUCK_BOX = 0xF1F5F9
TRUCK_CAB = 0x2563EB
TRUCK_ROOF = 0xDBEAFE
GLASS = 0x1F2A44
LIGHT = 0xFDE68A
TYRE = 0x1E2430
SCOOTER = 0x18A999
SCOOTER_DARK = 0x0F5F57
SEAT = 0x27303F
BIKE = 0x1AA79B
CRATE = 0x9A6235
CRATE_TOP = 0xC58A52

TILE_GAP = 0.14
SLAB_SPAN = 2 * (HALF - TILE_GAP)


def slab_into(piece, color, top=0.0, gap=TILE_GAP):
    span = 2 * (HALF - gap)
    piece.box(0, 0, BASE, span, span, top - BASE, color)


def slab(name, color, top=0.0, gap=TILE_GAP, cap=12):
    piece = Piece(name, cap)
    slab_into(piece, color, top, gap)
    return piece


def pad(piece, color, top=0.08):
    """A raised pavement slab under a landmark; the structure stands on top."""
    slab_into(piece, color, top)


def road_marks():
    piece = Piece("RoadMark", 30)
    # Three dashes along north-south; turns=1 in the renderer makes them east-west.
    for y0, y1 in ((-1.5, -0.55), (-0.25, 0.25), (0.55, 1.5)):
        piece.rect(-0.085, y0, 0.085, y1, 0.014, MARK)
    return piece


def lane():
    piece = slab("Lane", LANE, cap=40)
    piece.rect(-1.55, -1.45, -1.38, 1.45, 0.014, LANE_MARK)
    piece.rect(1.38, -1.45, 1.55, 1.45, 0.014, LANE_MARK)
    return piece


def bike_mark():
    """A simple white bicycle mark laid over the bike lane."""
    piece = Piece("LaneMark", 90)
    piece.ring(0.24, 0.14, 0.016, LANE_MARK, sides=12)
    piece.bar(-0.3, 0.0, 0.3, 0.0, 0.08, 0.014, 0.02, LANE_MARK)
    piece.bar(-0.15, -0.32, 0.2, 0.32, 0.07, 0.014, 0.02, LANE_MARK)
    piece.bar(-0.15, 0.32, 0.2, -0.32, 0.07, 0.014, 0.02, LANE_MARK)
    return piece


def ground():
    piece = slab("Ground", GROUND, cap=40)
    for x, y in ((-1.1, -1.0), (0.7, -1.2), (-0.4, 0.2), (1.2, 0.6), (-1.3, 1.1), (0.5, 1.3)):
        piece.rect(x - 0.07, y - 0.07, x + 0.07, y + 0.07, 0.014, GROUND_DOT)
    return piece


def water():
    piece = slab("Water", WATER, top=-0.06, cap=60)
    for x0, y0, x1, y1 in ((-1.3, -1.05, -0.35, -0.9), (0.15, -0.35, 1.2, -0.2), (-1.05, 0.45, -0.05, 0.6), (0.45, 1.15, 1.3, 1.3)):
        piece.rect(x0, y0, x1, y1, -0.045, WATER_LIGHT)
    return piece


def building(name, wall, roof, height, wide=3.0, deep=2.9, cols=3, rooftop=None, cap=320):
    piece = Piece(name, cap)
    piece.box(0, 0, 0.0, wide, deep, height, wall, top=roof)
    piece.box(0, 0, height, wide + 0.1, deep + 0.1, 0.1, roof, top=roof)
    if rooftop is not None:
        rx, ry, rw, rd, rh = rooftop
        piece.box(rx, ry, height + 0.1, rw, rd, rh, ROOF_DETAIL, top=0xE8EEF7)
    rows = max(1, int((height - 0.55) / 0.62))
    xs = [-wide / 2 + wide * (i + 0.5) / cols for i in range(cols)]
    for r in range(rows):
        z = 0.3 + r * 0.62
        if z + 0.4 > height - 0.08:
            break
        for x in xs:
            piece.box(x, -deep / 2, z, 0.36, 0.08, 0.38, WINDOW)
    return piece


def building_e():
    """A stepped block: broad podium with a narrower tower."""
    piece = Piece("Building_E", 340)
    piece.box(0, 0, 0.0, 3.2, 3.1, 1.05, 0xB4C5E2, top=0xE9EFF8)
    piece.box(0, 0, 1.05, 2.2, 2.1, 1.55, 0xB0C2E0, top=0xEEF3FB)
    piece.box(0, 0, 2.6, 2.3, 2.2, 0.1, 0xE2E9F5, top=0xEEF3FB)
    for x in (-1.1, 0.0, 1.1):
        piece.box(x, -1.55, 0.32, 0.4, 0.08, 0.42, WINDOW)
    for x in (-0.55, 0.55):
        piece.box(x, -1.05, 1.45, 0.36, 0.08, 0.42, WINDOW)
    return piece


def depot():
    piece = Piece("Depot", 300)
    pad(piece, DEPOT_PAD)
    piece.box(0, -0.1, 0.08, 3.3, 2.9, 2.2, DEPOT, top=DEPOT_ROOF)
    piece.box(0, -0.1, 2.28, 3.42, 3.02, 0.14, DEPOT_ROOF, top=0xE5EEFF)
    piece.box(0, -1.58, 0.08, 1.7, 0.1, 1.45, 0xFFFFFF)
    for z in (0.42, 0.78, 1.14):
        piece.box(0, -1.64, z, 1.7, 0.03, 0.06, 0xC6D4EE)
    piece.box(0, -1.58, 1.72, 2.4, 0.08, 0.28, 0xFFFFFF)
    piece.box(0.8, 0.5, 2.42, 0.6, 0.6, 0.3, ROOF_DETAIL, top=0xE5EEFF)
    return piece


def charger():
    piece = Piece("Charger", 240)
    pad(piece, CHARGER_PAD, top=0.06)
    piece.ring(1.35, 1.05, 0.09, CHARGER_GLOW, sides=20)
    piece.box(0, 0.25, 0.06, 0.72, 0.72, 1.68, CHARGER, top=CHARGER_LIGHT)
    piece.box(0, -0.12, 1.05, 0.42, 0.06, 0.42, CHARGER_LIGHT)
    piece.box(0, 0.25, 1.74, 0.88, 0.88, 0.16, CHARGER_GLOW, top=CHARGER_LIGHT)
    bolt = [(-0.15, 0.62), (0.28, 0.62), (0.05, 0.12), (0.42, 0.12), (-0.25, -0.62), (-0.02, -0.08), (-0.38, -0.08)]
    piece.flat([(x * 0.72, y * 0.72 - 1.08) for x, y in bolt], 0.095, CHARGER)
    return piece


def kitchen():
    piece = Piece("Kitchen", 360)
    pad(piece, KITCHEN_PAD)
    piece.box(0, 0.1, 0.08, 3.0, 2.7, 1.75, KITCHEN, top=KITCHEN_ROOF)
    piece.box(0, 0.1, 1.83, 3.12, 2.82, 0.12, KITCHEN_ROOF, top=0xFDE9B8)
    for i in range(6):
        x = -1.25 + i * 0.5
        piece.box(x, -1.46, 1.02, 0.5, 0.42, 0.12, AWNING_RED if i % 2 == 0 else AWNING_WHITE)
    piece.box(-0.75, -1.26, 0.08, 0.66, 0.08, 0.85, 0x7C3A0E)
    piece.box(0.55, -1.26, 0.42, 0.9, 0.08, 0.5, 0xFFF7DC)
    piece.box(0.55, -1.27, 0.67, 0.95, 0.06, 0.06, KITCHEN_ROOF)
    piece.box(0.85, 0.55, 1.95, 0.55, 0.55, 0.55, KITCHEN_ROOF, top=0xB45309)
    return piece


def house(name, pad_color, wall, roof, ridge, door, window, chimney=None, cap=200):
    piece = Piece(name, cap)
    pad(piece, pad_color)
    piece.box(0, 0, 0.08, 2.7, 2.5, 1.35, wall)
    bottom = [Vector((-1.55, -1.45, 1.43)), Vector((1.55, -1.45, 1.43)), Vector((1.55, 1.45, 1.43)), Vector((-1.55, 1.45, 1.43))]
    top = [Vector((-0.18, -0.16, 2.62)), Vector((0.18, -0.16, 2.62)), Vector((0.18, 0.16, 2.62)), Vector((-0.18, 0.16, 2.62))]
    piece.prism(bottom, top, roof, top_color=ridge)
    piece.box(0.55, -1.28, 0.08, 0.5, 0.08, 0.9, door)
    piece.box(-0.65, -1.28, 0.55, 0.55, 0.08, 0.5, window)
    piece.box(-0.65, -1.29, 0.8, 0.6, 0.06, 0.05, door)
    if chimney is not None:
        piece.box(-0.9, 0.45, 1.9, 0.42, 0.42, 0.75, chimney, top=0x9CA3AF)
    return piece


def works():
    piece = Piece("Works", 200)
    slab_into(piece, ROAD)
    piece.box(0, 0.05, 0.02, 3.1, 0.16, 0.62, WORKS_YELLOW)
    for x in (-1.05, 0.0, 1.05):
        piece.box(x, 0.05, 0.02, 0.34, 0.17, 0.62, WORKS_DARK)
    for x in (-1.5, 1.5):
        piece.box(x, 0.05, 0.02, 0.18, 0.18, 0.8, WORKS_DARK)
    for x in (-0.95, 0.95):
        piece.box(x, -1.05, 0.02, 0.5, 0.5, 0.08, CONE_WHITE)
        piece.stack(x, -1.05, [(0.2, 0.1), (0.08, 0.55)], CONE, sides=8)
    return piece


def wheels(piece, xs, ys):
    for x in xs:
        for y in ys:
            piece.box(x, y, 0.0, 0.16, 0.46, 0.3, TYRE)


def van():
    piece = Piece("Van", 220)
    wheels(piece, (-0.63, 0.63), (-0.72, 0.72))
    piece.box(0, -0.05, 0.18, 1.25, 2.3, 0.68, VAN_BODY, top=VAN_ROOF)
    piece.box(0, 0.78, 0.85, 1.02, 0.4, 0.07, GLASS)
    piece.box(0, -0.75, 0.86, 0.95, 0.55, 0.05, VAN_ROOF)
    for x in (-0.4, 0.4):
        piece.box(x, 1.12, 0.5, 0.26, 0.08, 0.16, LIGHT)
    piece.box(0, -1.22, 0.38, 0.98, 0.05, 0.38, VAN_ROOF)
    return piece


def truck():
    piece = Piece("Truck", 240)
    wheels(piece, (-0.68, 0.68), (-0.95, 0.15, 1.02))
    piece.box(0, 0.85, 0.18, 1.2, 0.8, 0.85, TRUCK_CAB, top=TRUCK_ROOF)
    piece.box(0, 1.02, 1.03, 1.0, 0.36, 0.07, GLASS)
    piece.box(0, -0.45, 0.18, 1.3, 1.55, 1.12, TRUCK_BOX, top=TRUCK_ROOF)
    piece.box(0, -0.45, 0.82, 1.32, 1.57, 0.16, VAN_BODY)
    piece.box(0, 1.26, 0.5, 0.96, 0.06, 0.2, GLASS)
    for x in (-0.38, 0.38):
        piece.box(x, 1.27, 0.34, 0.24, 0.06, 0.14, LIGHT)
    return piece


def scooter():
    piece = Piece("Scooter", 160)
    piece.box(0, -0.82, 0.0, 0.24, 0.46, 0.3, TYRE)
    piece.box(0, 0.82, 0.0, 0.24, 0.46, 0.3, TYRE)
    piece.box(0, 0, 0.18, 0.42, 1.55, 0.26, SCOOTER, top=SCOOTER)
    piece.box(0, 0.68, 0.4, 0.55, 0.2, 0.68, SCOOTER, top=SCOOTER_DARK)
    piece.box(0, 0.76, 1.08, 0.8, 0.1, 0.09, SEAT)
    piece.box(0, -0.3, 0.44, 0.42, 0.72, 0.13, SEAT)
    piece.box(0, 0.79, 0.82, 0.2, 0.06, 0.15, LIGHT)
    piece.box(0, -0.82, 0.3, 0.3, 0.05, 0.14, 0xD3382F)
    return piece


def bike():
    piece = Piece("Bike", 180)
    piece.box(0, -0.95, 0.0, 0.15, 0.62, 0.36, TYRE)
    piece.box(0, 0.95, 0.0, 0.15, 0.62, 0.36, TYRE)
    piece.box(0, 0.05, 0.24, 0.17, 1.95, 0.14, BIKE)
    piece.box(0, -0.5, 0.2, 0.92, 0.92, 0.6, CRATE, top=CRATE_TOP)
    piece.box(0, 0.88, 0.28, 0.1, 0.12, 0.65, BIKE)
    piece.box(0, 0.9, 0.93, 0.8, 0.09, 0.09, SEAT)
    piece.box(0, 0.22, 0.78, 0.36, 0.5, 0.12, SEAT)
    return piece


def pieces():
    return [
        slab("Road", ROAD),
        slab("Hidden", 0xC7D3E3, top=-0.04),
        road_marks(),
        lane(),
        bike_mark(),
        ground(),
        water(),
        slab("Pavement", PAVEMENT),
        building("Building_A", 0xAFC1DF, 0xEDF2FA, 2.2, rooftop=(0.6, 0.4, 0.8, 0.7, 0.28)),
        building("Building_B", 0xBACBE6, 0xE5ECF7, 3.0),
        building("Building_C", 0xA8BCDA, 0xF0F4FB, 3.8, rooftop=(-0.5, 0.35, 0.7, 0.7, 0.3)),
        building("Building_D", 0xC3D1EB, 0xE1E9F5, 4.6),
        building_e(),
        depot(),
        charger(),
        kitchen(),
        house("House", HOUSE_WAIT_PAD, HOUSE_WAIT_WALL, HOUSE_WAIT_ROOF, 0x9B6CF0, HOUSE_WAIT_DOOR, HOUSE_WAIT_LIGHT, chimney=0x9CA3AF),
        house("HouseIdle", HOUSE_IDLE_PAD, HOUSE_IDLE_WALL, HOUSE_IDLE_ROOF, 0xC7BFD9, HOUSE_IDLE_DOOR, HOUSE_IDLE_WINDOW),
        works(),
        van(),
        truck(),
        scooter(),
        bike(),
    ]


def check(obj, piece):
    return bounds_check(obj, piece, max_height=5.0, within=True)


def main():
    args = sys.argv[sys.argv.index("--") + 1:] if "--" in sys.argv else []
    export_kit(pieces(), os.path.abspath(args[0] if args else DEFAULT_OUT), check)


if __name__ == "__main__":
    main()
