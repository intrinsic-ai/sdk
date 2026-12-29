# Copyright 2026 Intrinsic Innovation LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     https://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

load("@aspect_rules_ts//ts:defs.bzl", "ts_project")

ts_project(
    name = "lib",
    srcs = [
        "camera.ts",
        "colors.ts",
        "debug.ts",
        "frame_tracker.ts",
        "geometry_loader_service.ts",
        "geometry_service_shape_loader.ts",
        "index.ts",
        "input/intr_orbit_controls.ts",
        "input/pointer_router.ts",
        "input/user_input_mode.ts",
        "input/user_input_mode_manager.ts",
        "materials.ts",
        "object_state_manager.ts",
        "picker_manager.ts",
        "rendering/outline_renderer.ts",
        "rendering/render_backend.ts",
        "rendering/render_effect_utils.ts",
        "rendering/render_effects.ts",
        "rendering/renderer.ts",
        "rendering/webgl_render_backend.ts",
        "rendering/webgpu_effects_renderer.ts",
        "rendering/webgpu_render_backend.ts",
        "rendering/world_renderer_service.ts",
        "run_outside_change_detection.ts",
        "scene/phantom.ts",
        "scene/scene_updater.ts",
        "scene/world_root_node.ts",
        "scene/world_scene.ts",
        "scene/world_scene_nodes.ts",
        "shapes/bvh.ts",
        "shapes/collision_shape.ts",
        "shapes/frame_axes.ts",
        "shapes/ground_grid.ts",
        "shapes/intr_visual_shapes.ts",
        "shapes/margin_shape.ts",
        "shapes/primitives.ts",
        "shapes/scene_helper.ts",
        "signals.ts",
        "snapping.ts",
        "transformer/intr_transform_controls.ts",
        "transformer/rigid_object_target.ts",
        "transformer/transform_target.ts",
        "transformer/transformer.ts",
        "view_controller.ts",
        "view_widget.ts",
        "world_viewer.ts",
        "world_viewer_plugin.ts",
        "world_viewer_styles.ts",
        "world_workspace_service.ts",
    ],
    declaration = True,
    declaration_map = True,
    source_map = True,
    transpiler = "tsc",
    tsconfig = "//intrinsic/frontend/sdk:tsconfig",
    visibility = [
        "//intrinsic/frontend/sdk/world:__pkg__",
    ],
    deps = [
        "//intrinsic/frontend/sdk/world:node_modules/@angular/core",
        "//intrinsic/frontend/sdk/world:node_modules/@intrinsic-ai/angular",
        "//intrinsic/frontend/sdk/world:node_modules/@intrinsic-ai/core",
        "//intrinsic/frontend/sdk/world:node_modules/@intrinsic-ai/types",
        "//intrinsic/frontend/sdk/world:node_modules/@types/three",
        "//intrinsic/frontend/sdk/world:node_modules/rxjs",
        "//intrinsic/frontend/sdk/world:node_modules/three",
        "//intrinsic/frontend/sdk/world:node_modules/three-mesh-bvh",
        "//intrinsic/frontend/sdk/world/editor:lib",
        "//intrinsic/frontend/sdk/world/loaders:lib",
        "//intrinsic/frontend/sdk/world/loaders/basic_asset_depot:lib",
        "//intrinsic/frontend/sdk/world/model:lib",
        "//intrinsic/frontend/sdk/world/service_interfaces:lib",
        "//intrinsic/frontend/sdk/world/utils:lib",
        "//intrinsic/frontend/sdk/world/view/selection_manager:lib",
    ],
)
