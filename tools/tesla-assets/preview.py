"""Render a Tesla map with the exported tile kit, from the game's camera angle.

    blender --background --factory-startup --python tools/tesla-assets/preview.py -- \
        --map games/tesla/maps/classic.json --out tmp/classic.png \
        [--tile-px 80] [--theme light|dark] [--start 9,7] [--drive RRRRRLL] [--centre 7,5 --span 5]

`--drive` moves the car (U, D, L, R), leaving its trail and marking the parks it crosses.
"""

import argparse
import json
import math
import os
import sys

import bpy
from mathutils import Vector

HERE = os.path.dirname(os.path.abspath(__file__))
KIT = os.path.join(HERE, "../../web/src/lib/tesla/scene/tesla-kit.glb")
TILE = 4.0
PITCH = math.radians(65)
STEPS = {"U": (0, -1), "R": (1, 0), "D": (0, 1), "L": (-1, 0)}
TURNS = {"U": 0, "L": 1, "D": 2, "R": 3}  # quarter turns counter-clockwise from north
# Neighbour masks as NESW bits, for the kit's unrotated road pieces.
ROADS = {"Road_Straight": 0b1010, "Road_Corner": 0b1100, "Road_Tee": 0b1101, "Road_Cross": 0b1111, "Road_End": 0b1000}
THEMES = {
    "light": {"sun": 2.4, "sun_color": (1, 0.94, 0.84), "ambient": (0.80, 0.86, 1.0), "strength": 0.38, "ground": (0.62, 0.30, 0.16)},
    "dark": {"sun": 1.4, "sun_color": (0.62, 0.72, 1.0), "ambient": (0.30, 0.36, 0.62), "strength": 0.6, "ground": (0.10, 0.055, 0.04)},
}


def road_piece(is_drivable, x, y):
    """Piece name and quarter turns for a road tile."""
    for dx in (0, -1):
        for dy in (0, -1):
            if all(is_drivable(x + dx + i, y + dy + j) for i in (0, 1) for j in (0, 1)):
                return "Road_Plain", 0
    mask = 0
    for step in "URDL":
        dx, dy = STEPS[step]
        mask = mask << 1 | is_drivable(x + dx, y + dy)
    for name, base in ROADS.items():
        for turns in range(4):
            # A counter-clockwise turn moves east to north: rotate the bits left.
            if ((base << turns | base >> (4 - turns)) & 0b1111) == mask:
                return name, turns
    return "Road_Plain", 0


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--map", required=True)
    parser.add_argument("--out", required=True)
    parser.add_argument("--tile-px", type=int, default=80)
    parser.add_argument("--theme", choices=THEMES, default="light")
    parser.add_argument("--start")
    parser.add_argument("--drive", default="")
    parser.add_argument("--centre")
    parser.add_argument("--span", type=float)
    args = parser.parse_args(sys.argv[sys.argv.index("--") + 1:])

    with open(args.map, encoding="utf-8") as source:
        rows = json.load(source)["layout"]
    height, width = len(rows), len(rows[0])
    homes = [(x, y) for y in range(height) for x in range(width) if rows[y][x] == "H"]

    def is_drivable(x, y):
        return 0 <= x < width and 0 <= y < height and rows[y][x] not in "BW"

    bpy.ops.wm.read_factory_settings(use_empty=True)
    bpy.ops.import_scene.gltf(filepath=KIT)
    scene = bpy.context.scene
    kit = {obj.name: obj.data for obj in scene.objects if obj.type == "MESH"}
    for obj in list(scene.objects):
        bpy.data.objects.remove(obj)

    material = bpy.data.materials.new("KitPreview")
    material.use_nodes = True
    nodes, links = material.node_tree.nodes, material.node_tree.links
    nodes["Principled BSDF"].inputs["Roughness"].default_value = 0.85
    colour = nodes.new("ShaderNodeVertexColor")
    links.new(colour.outputs["Color"], nodes["Principled BSDF"].inputs["Base Color"])
    for mesh in kit.values():
        assert mesh.color_attributes, f"{mesh.name}: vertex colours missing from the GLB"
        mesh.materials.clear()
        mesh.materials.append(material)
    colour.layer_name = next(iter(kit.values())).color_attributes[0].name

    def world(x, y):
        return Vector(((x - (width - 1) / 2) * TILE, ((height - 1) / 2 - y) * TILE, 0))

    def place(name, x, y, turns=0):
        obj = bpy.data.objects.new(name, kit[name])
        obj.location = world(x, y)
        obj.rotation_euler.z = turns * math.pi / 2
        scene.collection.objects.link(obj)

    x, y = map(int, args.start.split(",")) if args.start else homes[0]
    visited, heading = set(), 0
    for step in args.drive:
        heading = TURNS[step]
        place("Trail", x, y, heading)
        x, y = x + STEPS[step][0], y + STEPS[step][1]
        assert is_drivable(x, y), f"--drive leaves the road at {x},{y}"
        if rows[y][x] == "P":
            visited.add((x, y))
    place("Car", x, y, heading)

    for y, row in enumerate(rows):
        for x, kind in enumerate(row):
            if kind == "B":
                key = (x * 73856093 ^ y * 19349663) >> 3
                place("Building_" + "ABCABCD"[key % 7], x, y, key // 7 % 4)
            elif kind == "P":
                place("Park", x, y)
                place("ParkDone" if (x, y) in visited else "ParkMarker", x, y)
            elif kind in "HSW":
                place({"H": "Home", "S": "Charger", "W": "Water"}[kind], x, y)
            else:
                name, turns = road_piece(is_drivable, x, y)
                place(name, x, y, turns)

    theme = THEMES[args.theme]
    bpy.ops.mesh.primitive_plane_add(size=2000, location=(0, 0, -0.3))
    ground = bpy.data.materials.new("Ground")
    ground.use_nodes = True
    ground.node_tree.nodes["Principled BSDF"].inputs["Base Color"].default_value = (*theme["ground"], 1)
    ground.node_tree.nodes["Principled BSDF"].inputs["Roughness"].default_value = 1
    bpy.context.object.data.materials.append(ground)

    sun = bpy.data.lights.new("Sun", "SUN")
    sun.energy, sun.color, sun.angle = theme["sun"], theme["sun_color"], math.radians(3)
    sun_object = bpy.data.objects.new("Sun", sun)
    sun_object.rotation_euler = Vector((0.55, -0.35, -1.0)).to_track_quat("-Z", "Y").to_euler()
    scene.collection.objects.link(sun_object)
    scene.world = bpy.data.worlds.new("Sky")
    scene.world.use_nodes = True
    background = scene.world.node_tree.nodes["Background"]
    background.inputs["Color"].default_value = (*theme["ambient"], 1)
    background.inputs["Strength"].default_value = theme["strength"]

    across = args.span or width + 1
    down = args.span or (height + 1) * math.sin(PITCH)
    camera = bpy.data.cameras.new("Camera")
    camera.type, camera.clip_end = "ORTHO", 1000
    camera.sensor_fit, camera.ortho_scale = "HORIZONTAL", across * TILE
    camera_object = bpy.data.objects.new("Camera", camera)
    camera_object.rotation_euler.x = math.pi / 2 - PITCH
    target = world(*map(float, args.centre.split(","))) if args.centre else Vector()
    camera_object.location = target + Vector((0, -math.cos(PITCH), math.sin(PITCH))) * 300
    scene.collection.objects.link(camera_object)
    scene.camera = camera_object

    scene.render.engine = "CYCLES"
    scene.cycles.samples = 48
    scene.cycles.use_denoising = True
    scene.view_settings.view_transform = "Standard"
    scene.render.resolution_x = round(across * args.tile_px)
    scene.render.resolution_y = round(down * args.tile_px)
    scene.render.filepath = os.path.abspath(args.out)
    bpy.ops.render.render(write_still=True)
    print(f"PREVIEW_OK {scene.render.resolution_x}x{scene.render.resolution_y} {args.out}")


if __name__ == "__main__":
    main()
