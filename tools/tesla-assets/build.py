"""Build the Tesla Road Trip 3D tile kit from primitives.

    blender --background --factory-startup --python tools/tesla-assets/build.py -- [out.glb]

Every piece is one mesh centred on its tile, using one shared vertex-coloured material, so the web
renderer can instance it. 1 tile = 4 m. Blender axes: +X east, +Y north, +Z up; the car faces north.
See docs/tesla-3d-view.md for the clearance and height rules asserted below.
"""

import math
import os
import sys

import bmesh
import bpy
from mathutils import Vector

HERE = os.path.dirname(os.path.abspath(__file__))
DEFAULT_OUT = os.path.join(HERE, "../../web/src/lib/tesla/scene/tesla-kit.glb")

HALF = 2.0  # half a tile
CORRIDOR = 0.95  # half-width of the drivable cross
MAX_HEIGHT = 2.25
MAX_SOUTH_PROP = 0.4
BASE = -0.35  # underside of solid tiles
SHOULDER = 0.45

ASPHALT = 0x5B5654
CREAM = 0xF6E7C6
SAND = 0xDDAF7F
CLAY = 0xC98F64
HOME_RED = 0xC93A32
PARK_GREEN = 0x4F9E58
CHARGER_YELLOW = 0xF0B92B
WATER_BLUE = 0x3F97CC
LEAF = 0x2F7443
LEAF_LIGHT = 0x67B061
CACTUS = 0x6C8558
WHITE = 0xF7F5F0
INK = 0x23272C
GOLD = 0xFFC933
WINDOW = 0x5A4A45


def linear(hex_value):
    channels = [((hex_value >> shift) & 255) / 255 for shift in (16, 8, 0)]
    return (*(c / 12.92 if c <= 0.04045 else ((c + 0.055) / 1.055) ** 2.4 for c in channels), 1.0)


class Piece:
    """Accumulates coloured faces for one mesh."""

    def __init__(self, name, cap):
        self.name, self.cap = name, cap
        self.faces = []  # (points, hex colour, smooth)

    def flat(self, points, z, color):
        """Horizontal polygon facing up."""
        area = sum(a[0] * b[1] - b[0] * a[1] for a, b in zip(points, points[1:] + points[:1]))
        ordered = points if area > 0 else points[::-1]
        self.faces.append(([Vector((x, y, z)) for x, y in ordered], color, False))

    def rect(self, x0, y0, x1, y1, z, color):
        self.flat([(x0, y0), (x1, y0), (x1, y1), (x0, y1)], z, color)

    def wall(self, a, b, z, height, color):
        """Upright rectangle from a to b, facing the right-hand side of that direction."""
        self.faces.append(([Vector((*a, z)), Vector((*b, z)), Vector((*b, z + height)), Vector((*a, z + height))],
                           color, False))

    def convex(self, faces, color, smooth=False):
        """Faces of a convex solid, turned outwards."""
        points = [p for face in faces for p in face]
        centre = sum(points, Vector()) / len(points)
        for face in faces:
            normal = (face[1] - face[0]).cross(face[2] - face[1])
            if normal.dot(sum(face, Vector()) / len(face) - centre) < 0:
                face = face[::-1]
            self.faces.append((face, color, smooth))

    def prism(self, bottom, top, color, top_color=None):
        """Solid between two matching rings, without the unseen underside."""
        count = len(bottom)
        sides = [[bottom[i], bottom[(i + 1) % count], top[(i + 1) % count], top[i]] for i in range(count)]
        start = len(self.faces)
        self.convex([*sides, list(top)], color)
        if top_color is not None:
            points, _, smooth = self.faces[start + count]
            self.faces[start + count] = (points, top_color, smooth)

    def box(self, x, y, z, width, depth, height, color, top=None):
        w, d = width / 2, depth / 2
        ring = [(x - w, y - d), (x + w, y - d), (x + w, y + d), (x - w, y + d)]
        self.prism([Vector((*p, z)) for p in ring], [Vector((*p, z + height)) for p in ring], color, top)

    def stack(self, x, y, rings, color, sides=6):
        """Tapering column from (radius, z) rings; the last ring is capped."""
        loops = [
            [Vector((x + r * math.cos(a), y + r * math.sin(a), z))
             for a in (2 * math.pi * (i + 0.5) / sides for i in range(sides))]
            for r, z in rings
        ]
        faces = [[a[i], a[(i + 1) % sides], b[(i + 1) % sides], b[i]]
                 for a, b in zip(loops, loops[1:]) for i in range(sides)]
        self.convex([*faces, loops[-1]], color)

    def loft(self, stations, color, sides=16, power=3.5):
        """Smooth body along Y from (y, half width, z low, z high) sections."""
        def bulge(value):
            return math.copysign(abs(value) ** (2 / power), value)

        loops = []
        for y, width, low, high in stations:
            mid, half = (low + high) / 2, (high - low) / 2
            loops.append([Vector((width * bulge(math.cos(a)), y, mid + half * bulge(math.sin(a))))
                          for a in (2 * math.pi * i / sides for i in range(sides))])
        faces = [[a[i], a[(i + 1) % sides], b[(i + 1) % sides], b[i]]
                 for a, b in zip(loops, loops[1:]) for i in range(sides)]
        self.convex([*faces, loops[0], loops[-1]], color, smooth=True)

    def object(self, material, collection):
        bm = bmesh.new()
        layer = bm.loops.layers.float_color.new("Color")
        for points, color, smooth in self.faces:
            face = bm.faces.new([bm.verts.new(p) for p in points])
            face.smooth = smooth
            for loop in face.loops:
                loop[layer] = linear(color)
        bmesh.ops.remove_doubles(bm, verts=bm.verts, dist=1e-5)
        bmesh.ops.triangulate(bm, faces=bm.faces)
        mesh = bpy.data.meshes.new(self.name)
        bm.to_mesh(mesh)
        bm.free()
        mesh.color_attributes.active_color = mesh.color_attributes["Color"]
        mesh.color_attributes.render_color_index = 0
        mesh.materials.append(material)
        obj = bpy.data.objects.new(self.name, mesh)
        collection.objects.link(obj)
        return obj


# ---- terrain ----------------------------------------------------------------

def slab(piece, color):
    piece.box(0, 0, BASE, 2 * HALF, 2 * HALF, -BASE, color)


def road(name, open_sides):
    """`open_sides` is a subset of "NESW". Shoulders close the other sides."""
    piece = Piece(name, 80)
    slab(piece, ASPHALT)
    unit = {"N": (0, 1), "E": (1, 0), "S": (0, -1), "W": (-1, 0)}
    inner = HALF - SHOULDER
    for side, (dx, dy) in unit.items():
        if side in open_sides:
            # Edge dashes meet the neighbour's, giving one continuous dashed line.
            x, y = dx * 1.775, dy * 1.775
            w, d = (0.45, 0.14) if dx else (0.14, 0.45)
            piece.rect(x - w / 2, y - d / 2, x + w / 2, y + d / 2, 0.012, CREAM)
        else:
            x, y = dx * (HALF - SHOULDER / 2), dy * (HALF - SHOULDER / 2)
            w, d = (SHOULDER, 2 * HALF) if dx else (2 * HALF, SHOULDER)
            piece.box(x, y, 0, w, d, 0.06, SAND)
    for a, b in ("NE", "SE", "SW", "NW"):
        sx, sy = unit[b][0], unit[a][1]
        if a in open_sides and b in open_sides:
            piece.box(sx * (HALF - SHOULDER / 2), sy * (HALF - SHOULDER / 2), 0, SHOULDER, SHOULDER, 0.06, SAND)
        elif a not in open_sides and b not in open_sides:
            piece.flat([(sx * inner, sy * inner), (sx * (inner - 0.9), sy * inner), (sx * inner, sy * (inner - 0.9))],
                       0.06, SAND)
    if open_sides == "NS":
        piece.rect(-0.07, -0.45, 0.07, 0.45, 0.012, CREAM)
    if open_sides == "NE":
        def arc(radius, angle):
            return (HALF + radius * math.cos(angle), HALF + radius * math.sin(angle))
        start, stop = math.radians(212), math.radians(238)
        middle = (start + stop) / 2
        piece.flat([arc(1.93, start), arc(1.93, middle), arc(1.93, stop),
                    arc(2.07, stop), arc(2.07, middle), arc(2.07, start)], 0.012, CREAM)
    return piece


def pad(piece, color):
    slab(piece, CREAM)
    piece.rect(-1.86, -1.86, 1.86, 1.86, 0.01, color)


def home():
    piece = Piece("Home", 250)
    pad(piece, HOME_RED)
    piece.flat([(-0.85, 0.05), (0.85, 0.05), (0, 0.85)], 0.02, WHITE)
    piece.rect(-0.58, -0.7, 0.58, 0.05, 0.02, WHITE)
    piece.rect(-0.17, -0.7, 0.17, -0.2, 0.024, HOME_RED)
    # House in the north-west corner.
    x, y, w, d, wall, ridge = -1.46, 1.46, 0.43, 0.38, 0.85, 1.45
    piece.box(x, y, 0, 2 * w, 2 * d, wall, WHITE)
    w, d = w + 0.07, d + 0.08
    west = [Vector((x - w, y - d, wall)), Vector((x - w, y + d, wall)), Vector((x - w, y, ridge))]
    east = [p + Vector((2 * w, 0, 0)) for p in west]
    piece.convex([west, east, [west[0], east[0], east[2], west[2]], [west[1], east[1], east[2], west[2]],
                  [west[0], east[0], east[1], west[1]]], 0x9E2B26)
    # Mailbox in the south-east corner.
    piece.box(1.5, -1.5, 0, 0.09, 0.09, 0.22, INK)
    piece.box(1.5, -1.5, 0.22, 0.24, 0.4, 0.15, WHITE)
    return piece


def charger():
    piece = Piece("Charger", 200)
    pad(piece, CHARGER_YELLOW)
    piece.flat([(0.28, 0.9), (-0.55, -0.12), (0.02, -0.12)], 0.02, INK)
    piece.flat([(-0.28, -0.9), (0.55, 0.12), (-0.02, 0.12)], 0.02, INK)
    # Charging post in the north-east corner.
    piece.box(1.46, 1.46, 0, 0.8, 0.6, 0.12, CREAM)
    piece.box(1.46, 1.46, 0.12, 0.52, 0.34, 1.5, WHITE, top=HOME_RED)
    piece.rect(1.28, 1.36, 1.64, 1.56, 1.63, WHITE)
    piece.wall((1.3, 1.28), (1.62, 1.28), 0.7, 0.7, INK)
    for x in (-1.6, 1.6):  # low wheel stops
        piece.box(x, -1.6, 0, 0.5, 0.16, 0.14, CREAM)
    return piece


def park():
    piece = Piece("Park", 300)
    pad(piece, PARK_GREEN)
    for x, y, scale in ((-1.46, 1.46, 1.0), (1.46, 1.46, 0.86)):
        piece.stack(x, y, [(0.09, 0), (0.09, 0.5)], 0x7A5236, sides=4)
        piece.stack(x, y, [(0.26 * scale, 0.42), (0.5 * scale, 0.85 * scale), (0.42 * scale, 1.25 * scale),
                           (0.14 * scale, 1.6 * scale)], LEAF)
    for x, y, r, color in ((-1.52, -1.52, 0.36, LEAF_LIGHT), (1.5, -1.55, 0.32, LEAF_LIGHT), (1.55, -1.12, 0.17, LEAF)):
        piece.stack(x, y, [(r, 0), (r * 0.95, 0.18), (r * 0.45, 0.36)], color)
    return piece


def park_marker():
    """Raised gold star, removed once the park is visited."""
    piece = Piece("ParkMarker", 60)
    points = []
    for i in range(10):
        radius, angle = (0.92 if i % 2 == 0 else 0.5), math.pi / 2 + i * math.pi / 5
        points.append((radius * math.cos(angle), radius * math.sin(angle)))
    centre = Vector((0, 0, 0.62))
    for i, a in enumerate(points):
        b = points[(i + 1) % 10]
        a_low, b_low = Vector((*a, 0.25)), Vector((*b, 0.25))
        a_top, b_top = Vector((*a, 0.45)), Vector((*b, 0.45))
        piece.faces.append(([a_low, b_low, b_top, a_top], 0xD79A12, False))
        piece.faces.append(([a_top, b_top, centre], GOLD, False))
    return piece


def park_done():
    piece = Piece("ParkDone", 60)
    piece.flat([(-0.85, 0.02), (-0.6, 0.27), (-0.22, -0.11), (-0.22, -0.61)], 0.02, WHITE)
    piece.flat([(-0.22, -0.61), (0.85, 0.46), (0.6, 0.71), (-0.22, -0.11)], 0.02, WHITE)
    return piece


def windows(piece, x, y, width, depth, z, height):
    """One window strip on each wall of a block."""
    w, d, gap = width / 2, depth / 2, 0.012
    for a, b in (
        ((-0.6 * w, -d - gap), (0.6 * w, -d - gap)), ((w + gap, -0.6 * d), (w + gap, 0.6 * d)),
        ((0.6 * w, d + gap), (-0.6 * w, d + gap)), ((-w - gap, 0.6 * d), (-w - gap, -0.6 * d)),
    ):
        piece.wall((x + a[0], y + a[1]), (x + b[0], y + b[1]), z, height, WINDOW)


def building(name, wall, roof, blocks, extras=()):
    """Adobe blocks (x, y, width, depth, height) on a sandy lot."""
    piece = Piece(name, 120)
    slab(piece, SAND)
    for x, y, width, depth, height in blocks:
        piece.box(x, y, 0, width, depth, height, wall)
        piece.rect(x - width / 2 + 0.16, y - depth / 2 + 0.16, x + width / 2 - 0.16, y + depth / 2 - 0.16,
                   height + 0.012, roof)
        windows(piece, x, y, width, depth, height * 0.4, height * 0.28)
    for x, y, z, width, depth, height, color in extras:
        piece.box(x, y, z, width, depth, height, color)
    return piece


def rocks():
    """Building_D: a red-rock lot, so long blocks of buildings do not look repeated."""
    piece = Piece("Building_D", 120)
    slab(piece, SAND)
    piece.stack(-0.35, 0.35, [(1.35, 0), (1.2, 0.9), (0.85, 1.7), (0.6, 1.9)], 0xB06A48)
    piece.stack(1.05, -0.85, [(0.7, 0), (0.55, 0.7), (0.3, 0.95)], 0xBD7A55)
    piece.stack(-1.2, -1.3, [(0.17, 0), (0.17, 0.95)], CACTUS)
    piece.box(-0.98, -1.3, 0.45, 0.34, 0.14, 0.3, CACTUS)
    return piece


def water():
    piece = Piece("Water", 12)
    piece.rect(-HALF, -HALF, HALF, HALF, -0.22, WATER_BLUE)
    for x, y, w in ((-0.8, 0.9, 1.1), (0.7, -0.1, 1.3), (-0.5, -1.1, 0.9)):
        piece.rect(x - w / 2, y - 0.06, x + w / 2, y + 0.06, -0.21, 0x9FD3EE)
    return piece


def trail():
    """Runs from this tile's centre to the centre of the tile to the north."""
    piece = Piece("Trail", 2)
    piece.rect(-0.17, -0.17, 0.17, 2 * HALF + 0.17, 0.03, 0x4CC3F1)
    return piece


def arrow():
    """One-way marking towards the north side; one instance per allowed direction."""
    piece = Piece("Arrow", 12)
    piece.rect(-0.12, 0.3, 0.12, 0.95, 0.012, CREAM)
    piece.flat([(-0.42, 0.95), (0.42, 0.95), (0, 1.55)], 0.012, CREAM)
    return piece


def hazard():
    """Flat impact burst; the renderer lifts it above everything else."""
    piece = Piece("Hazard", 60)

    def burst(outer, inner):
        return [(r * math.cos(a), r * math.sin(a)) for r, a in
                ((outer if i % 2 == 0 else inner, math.pi / 2 + i * math.pi / 8) for i in range(16))]

    piece.flat(burst(1.15, 0.72), 0, 0xD3261D)
    piece.flat(burst(0.86, 0.56), 0.02, GOLD)
    piece.rect(-0.1, -0.12, 0.1, 0.5, 0.04, INK)
    piece.rect(-0.1, -0.44, 0.1, -0.24, 0.04, INK)
    return piece


# ---- car --------------------------------------------------------------------

def car():
    piece = Piece("Car", 2500)
    piece.loft([
        (-1.45, 0.50, 0.24, 0.60), (-1.38, 0.63, 0.20, 0.70), (-1.10, 0.72, 0.17, 0.75), (-0.40, 0.74, 0.16, 0.74),
        (0.40, 0.74, 0.16, 0.72), (0.95, 0.72, 0.17, 0.66), (1.28, 0.64, 0.20, 0.57), (1.45, 0.47, 0.24, 0.46),
    ], WHITE, sides=20)
    piece.loft([
        (-1.12, 0.46, 0.55, 0.74), (-0.72, 0.56, 0.55, 0.98), (-0.25, 0.59, 0.55, 1.08), (0.12, 0.58, 0.55, 1.05),
        (0.78, 0.50, 0.55, 0.68),
    ], 0x141B22, sides=16)
    piece.box(0, -0.2, 1.02, 0.95, 0.05, 0.065, WHITE)  # roof bar between the glass panels
    for side in (-1, 1):
        piece.box(side * 0.42, 1.34, 0.42, 0.26, 0.14, 0.11, 0xFFF3B8)
        piece.box(side * 0.40, -1.41, 0.58, 0.36, 0.09, 0.10, 0xD8261F)
        piece.box(side * 0.78, 0.48, 0.66, 0.14, 0.12, 0.10, WHITE)
        for y in (-0.88, 0.90):
            ring = [(y + 0.27 * math.cos(a), 0.27 + 0.27 * math.sin(a))
                    for a in (2 * math.pi * i / 14 for i in range(14))]
            inner = [Vector((side * 0.56, *p)) for p in ring]
            outer = [Vector((side * 0.76, *p)) for p in ring]
            piece.convex([[inner[i], inner[(i + 1) % 14], outer[(i + 1) % 14], outer[i]] for i in range(14)] + [outer], INK)
    return piece


def pieces():
    return [
        plain(),
        road("Road_Straight", "NS"), road("Road_Corner", "NE"), road("Road_Tee", "NEW"),
        road("Road_Cross", "NESW"), road("Road_End", "N"),
        home(), charger(), park(), park_marker(), park_done(),
        building("Building_A", 0xCF9C74, 0xE3BD95, [(0, 0, 3.4, 3.4, 1.75)],
                 [(0.8, 0.7, 1.75, 0.7, 0.6, 0.35, CREAM), (-0.8, -0.5, 1.75, 0.5, 0.5, 0.25, 0xB88763)]),
        building("Building_B", 0xBE8662, 0xD6A680, [(0, 0.75, 3.4, 1.9, 2.2), (-0.45, -0.98, 2.5, 1.5, 1.15)]),
        building("Building_C", 0xD8B48C, 0xE9CDA8, [(-0.75, 0.1, 1.9, 3.2, 1.5), (1.05, 0.85, 1.4, 1.7, 2.0)],
                 [(1.05, -0.95, 0, 0.9, 0.9, 0.3, CLAY)]),
        rocks(), water(), trail(), arrow(), hazard(), car(),
    ]


def plain():
    piece = Piece("Road_Plain", 12)
    slab(piece, ASPHALT)
    return piece


# ---- checks and export ------------------------------------------------------

DRIVABLE = {"Road_Plain", "Road_Straight", "Road_Corner", "Road_Tee", "Road_Cross", "Road_End", "Home", "Charger", "Park"}


def check(obj, piece):
    mesh = obj.data
    triangles = len(mesh.polygons)
    assert triangles <= piece.cap, f"{piece.name}: {triangles} triangles, cap {piece.cap}"
    assert max(v.co.z for v in mesh.vertices) <= MAX_HEIGHT, f"{piece.name}: taller than {MAX_HEIGHT} m"
    if piece.name not in {"Trail", "Car"}:
        assert all(max(abs(v.co.x), abs(v.co.y)) <= HALF + 1e-4 for v in mesh.vertices), f"{piece.name}: leaves its tile"
    if piece.name in DRIVABLE:
        for poly in mesh.polygons:
            points = [mesh.vertices[i].co for i in poly.vertices]
            top = max(p.z for p in points)
            if top <= 0.1:
                continue
            xs, ys = [p.x for p in points], [p.y for p in points]
            in_corner = all(min(axis) >= CORRIDOR - 1e-4 or max(axis) <= -CORRIDOR + 1e-4 for axis in (xs, ys))
            assert in_corner, f"{piece.name}: prop blocks the driving corridor"
            assert max(ys) > 0 or top <= MAX_SOUTH_PROP, f"{piece.name}: south prop hides the corridor"
    return triangles


def main():
    args = sys.argv[sys.argv.index("--") + 1:] if "--" in sys.argv else []
    out = os.path.abspath(args[0] if args else DEFAULT_OUT)
    bpy.ops.wm.read_factory_settings(use_empty=True)

    material = bpy.data.materials.new("Kit")
    material.use_nodes = True
    material.use_backface_culling = True
    nodes, links = material.node_tree.nodes, material.node_tree.links
    shader = nodes["Principled BSDF"]
    shader.inputs["Roughness"].default_value = 0.85
    colour = nodes.new("ShaderNodeVertexColor")
    colour.layer_name = "Color"
    links.new(colour.outputs["Color"], shader.inputs["Base Color"])

    kit = bpy.data.collections.new("Kit")
    bpy.context.scene.collection.children.link(kit)
    total = 0
    for piece in pieces():
        triangles = check(piece.object(material, kit), piece)
        total += triangles
        print(f"PIECE {piece.name} {triangles}/{piece.cap}")

    os.makedirs(os.path.dirname(out), exist_ok=True)
    bpy.ops.export_scene.gltf(filepath=out, export_format="GLB", export_animations=False, export_texcoords=False)
    print(f"BUILD_OK triangles={total} bytes={os.path.getsize(out)} glb={out}")


if __name__ == "__main__":
    main()
