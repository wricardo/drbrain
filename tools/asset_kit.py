"""Shared Blender helpers for drbrain's 3D board kits.

Every piece is one vertex-coloured mesh centred on its tile (x east, y north, z up), so the web
renderer can instance it. 1 tile = 4 m (HALF = 2 m). Run a kit's build.py headless:

    blender --background --factory-startup --python-exit-code 1 --python tools/<game>-assets/build.py
"""

import math
import os

import bmesh
import bpy
from mathutils import Vector

HALF = 2.0
BASE = -0.35
WHITE = 0xF7F5F0
INK = 0x23272C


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

    def bar(self, x0, y0, x1, y1, width, z, height, color, top=None):
        """Oriented box from (x0, y0) to (x1, y1) in plan."""
        dx, dy = x1 - x0, y1 - y0
        length = math.hypot(dx, dy)
        if length == 0:
            return
        nx, ny = (-dy / length) * width / 2, (dx / length) * width / 2
        ring = [(x0 - nx, y0 - ny), (x1 - nx, y1 - ny), (x1 + nx, y1 + ny), (x0 + nx, y0 + ny)]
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

    def ring(self, radius_outer, radius_inner, z, color, sides=24):
        """Flat annulus, built as quads between two circles."""
        for i in range(sides):
            a0 = 2 * math.pi * i / sides
            a1 = 2 * math.pi * (i + 1) / sides
            outer = [(radius_outer * math.cos(a), radius_outer * math.sin(a)) for a in (a0, a1)]
            inner = [(radius_inner * math.cos(a), radius_inner * math.sin(a)) for a in (a1, a0)]
            self.flat([*outer, *inner], z, color)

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


# ---- shared piece builders --------------------------------------------------

TILE_GAP = 0.14  # half a seam between neighbouring floor tiles, so the grid stays readable


def floor(name, color, cap=12):
    piece = Piece(name, cap)
    span = 2 * (HALF - TILE_GAP)
    piece.box(0, 0, BASE, span, span, -BASE, color)
    return piece


_DIGITS = {
    "0": "abcdef",
    "1": "bc",
    "2": "abged",
    "3": "abgcd",
    "4": "fgbc",
    "5": "afgcd",
    "6": "afgedc",
    "7": "abc",
    "8": "abcdefg",
    "9": "abfgcd",
}
_SEGMENTS = {
    "a": (-0.35, 0.62, 0.35, 0.74),
    "b": (0.35, 0.06, 0.47, 0.62),
    "c": (0.35, -0.62, 0.47, -0.06),
    "d": (-0.35, -0.74, 0.35, -0.62),
    "e": (-0.47, -0.62, -0.35, -0.06),
    "f": (-0.47, 0.06, -0.35, 0.62),
    "g": (-0.35, -0.06, 0.35, 0.06),
}


def digit(piece, value, z, color, scale=1.0, dx=0.0, dy=0.0):
    """Seven-segment digit centred at (dx, dy), drawn flat at height z."""
    for segment in _DIGITS.get(str(value), ""):
        x0, y0, x1, y1 = _SEGMENTS[segment]
        piece.rect(dx + x0 * scale, dy + y0 * scale, dx + x1 * scale, dy + y1 * scale, z, color)


def cookie(name, radius=1.2, cap=220):
    """A chocolate-chip cookie, matching @drbrain/ui Cookie.svelte."""
    piece = Piece(name, cap)
    sides = 18
    ring = lambda r, z: [Vector((r * math.cos(a), r * math.sin(a), z))
                         for a in (2 * math.pi * i / sides for i in range(sides))]
    piece.prism(ring(radius, 0.03), ring(radius, 0.18), 0x8A5A2B, 0xD9A066)
    chips = [(0.42, 0.5, 0.19), (-0.45, 0.36, 0.17), (-0.52, -0.35, 0.16), (0.3, -0.5, 0.18), (0.86, 0.05, 0.13), (-0.05, 0.02, 0.14)]
    for x, y, r in chips:
        piece.stack(x * radius, y * radius, [(r * radius, 0.18), (r * radius, 0.26)], 0x4A2C12, sides=8)
    return piece


def key_piece(name="Key", cap=140):
    """Flat key; white parts tint with the lock colour, the bow hole stays dark."""
    piece = Piece(name, cap)
    piece.stack(-0.85, 0.85, [(0.42, 0.02), (0.42, 0.16), (0.3, 0.24)], WHITE, sides=12)
    piece.stack(-0.85, 0.85, [(0.17, 0.24), (0.17, 0.27)], INK, sides=10)
    piece.bar(-0.55, 0.55, 1.05, -1.05, 0.2, 0.02, 0.14, WHITE)
    piece.bar(0.35, -0.35, 0.75, 0.05, 0.17, 0.02, 0.12, WHITE)
    piece.bar(0.68, -0.68, 1.0, -0.36, 0.17, 0.02, 0.12, WHITE)
    return piece


def door_closed(name="DoorClosed", cap=200):
    """Locked gate; white parts pick up the lock colour through the instance tint."""
    piece = Piece(name, cap)
    # Frame (mid-grey so the tint darkens it) and a solid tinted leaf.
    for side in (-1, 1):
        piece.box(side * 1.25, 0, 0.02, 0.42, 3.0, 1.2, 0x888888)
    piece.box(0, 0, 0.02, 2.1, 0.45, 1.08, WHITE, top=WHITE)
    # Padlock on the south face.
    piece.box(0, -0.28, 0.42, 0.42, 0.22, 0.36, 0x333333)
    piece.box(-0.13, -0.28, 0.78, 0.1, 0.2, 0.2, 0x333333)
    piece.box(0.13, -0.28, 0.78, 0.1, 0.2, 0.2, 0x333333)
    piece.box(0, -0.28, 0.98, 0.36, 0.2, 0.09, 0x333333)
    return piece


def door_open(name="DoorOpen", cap=120):
    """Open doorframe: only the posts remain, so the tile reads as passable."""
    piece = Piece(name, cap)
    for side in (-1, 1):
        piece.box(side * 1.25, 0, 0.02, 0.42, 3.0, 1.2, WHITE)
        piece.box(side * 1.25, 0, 1.22, 0.52, 3.0, 0.1, 0x888888)
    piece.bar(-1.0, 0, 1.0, 0, 0.16, 0.02, 0.04, 0x666666)
    return piece


def ring_piece(name, outer, inner, z, color, cap=120):
    piece = Piece(name, cap)
    piece.ring(outer, inner, z, color)
    return piece


def dart(name, color, top, cap=160, scale=1.0):
    """Arrowhead token matching the 2D miner/robot polygons, with a pale base rim."""
    piece = Piece(name, cap)
    outline = [(0, 15), (12, -12), (0, -6), (-12, -12)]
    big = [(x * 0.1 * scale * 1.16, y * 0.1 * scale * 1.16) for x, y in outline]
    body = [(x * 0.1 * scale, y * 0.1 * scale) for x, y in outline]
    piece.prism([Vector((x, y, 0.02)) for x, y in big], [Vector((x, y, 0.1)) for x, y in big], WHITE)
    piece.prism([Vector((x, y, 0.1)) for x, y in body], [Vector((x, y, 0.62)) for x, y in body], color, top)
    return piece


def trail_disc(name, color, cap=60):
    piece = Piece(name, cap)
    piece.stack(0, 0, [(0.42, 0.02), (0.42, 0.07)], color, sides=12)
    return piece


# ---- export -----------------------------------------------------------------

def export_kit(pieces, out, check):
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
    for piece in pieces:
        triangles = check(piece.object(material, kit), piece)
        total += triangles
        print(f"PIECE {piece.name} {triangles}/{piece.cap}")

    os.makedirs(os.path.dirname(out), exist_ok=True)
    bpy.ops.export_scene.gltf(filepath=out, export_format="GLB", export_animations=False, export_texcoords=False)
    print(f"BUILD_OK triangles={total} bytes={os.path.getsize(out)} glb={out}")


def bounds_check(obj, piece, max_height=2.25, within=True):
    mesh = obj.data
    triangles = len(mesh.polygons)
    assert triangles <= piece.cap, f"{piece.name}: {triangles} triangles, cap {piece.cap}"
    assert max(v.co.z for v in mesh.vertices) <= max_height, f"{piece.name}: taller than {max_height} m"
    if within:
        assert all(max(abs(v.co.x), abs(v.co.y)) <= HALF + 1e-4 for v in mesh.vertices), f"{piece.name}: leaves its tile"
    return triangles
