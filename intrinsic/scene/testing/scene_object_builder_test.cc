// Copyright 2026 Intrinsic Innovation LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Copyright 2026 Intrinsic Innovation LLC. All rights reserved.

#include "intrinsic/scene/testing/scene_object_builder.h"

#include <gmock/gmock.h>
#include <gtest/gtest.h>

#include "intrinsic/eigenmath/types.h"
#include "intrinsic/geometry/api/shape_factory.h"
#include "intrinsic/geometry/proto/v1/transformed_geometry.pb.h"
#include "intrinsic/math/pose3.h"
#include "intrinsic/scene/proto/v1/collision_rules.pb.h"
#include "intrinsic/scene/proto/v1/entity.pb.h"
#include "intrinsic/scene/proto/v1/scene_object.pb.h"
#include "intrinsic/util/proto/parse_text_proto.h"
#include "protobuf-matchers/protocol-buffer-matchers.h"

namespace intrinsic::scene_object {
namespace {

using ::intrinsic::ParseTextProtoOrDie;
using ::intrinsic::Pose3d;
using ::intrinsic::eigenmath::Vector3d;
using ::intrinsic::geo::MakeTransformedCenteredBox;
using ::intrinsic::geo::MakeTransformedSphere;
using TransformedGeometryProto =
    ::intrinsic_proto::geometry::v1::TransformedGeometry;
using ::intrinsic_proto::scene_object::v1::CollisionRules;
using ::intrinsic_proto::scene_object::v1::Entity;
using ::intrinsic_proto::scene_object::v1::Joint;
using ::intrinsic_proto::scene_object::v1::Link;
using ::intrinsic_proto::scene_object::v1::SceneObject;
using ::protobuf_matchers::EqualsProto;

// LinkBuilder populates collision, visual, custom, and empty geometry sets from
// both geo::TransformedGeometry values and raw TransformedGeometry protos.
TEST(LinkBuilderTest, BuildsNamedGeometrySetsByKind) {
  const TransformedGeometryProto visual_geo = ParseTextProtoOrDie(R"pb(
    geometry { geo_ref { renderable_ref: "cas://vis" } }
  )pb");
  const TransformedGeometryProto custom_geo = ParseTextProtoOrDie(R"pb(
    geometry { geo_ref { exact_geometry_ref: "cas://exact" } }
  )pb");

  const Link link = LinkBuilder()
                        .AddCollisionGeometry(
                            "col_0", MakeTransformedCenteredBox(0.1, 0.2, 0.3))
                        .AddVisualGeometry("vis_0", visual_geo)
                        .AddGeometry("custom_kind", "mesh_0", custom_geo)
                        .AddEmptyGeometrySet("empty_kind")
                        .Build();

  EXPECT_THAT(
      link, EqualsProto(R"pb(
        geometry_component {
          named_geometries {
            key: "Intrinsic_Collision"
            value {
              named_geometries {
                key: "col_0"
                value {
                  geometry {
                    inline_geometry_data {
                      exact_geometry {
                        primitive_set {
                          primitives {
                            shape { box { size { x: 0.1 y: 0.2 z: 0.3 } } }
                            ref_t_shape {
                              matrix4d {
                                rows: 4
                                cols: 4
                                values: [ 1, 0, 0, 0 ]
                                values: [ 0, 1, 0, 0 ]
                                values: [ 0, 0, 1, 0 ]
                                values: [ 0, 0, 0, 1 ]
                              }
                            }
                          }
                        }
                      }
                    }
                  }
                  ref_t_shape {
                    matrix4d {
                      rows: 4
                      cols: 4
                      values: [ 1, 0, 0, 0 ]
                      values: [ 0, 1, 0, 0 ]
                      values: [ 0, 0, 1, 0 ]
                      values: [ 0, 0, 0, 1 ]
                    }
                  }
                }
              }
            }
          }
          named_geometries {
            key: "Intrinsic_Visual"
            value {
              named_geometries {
                key: "vis_0"
                value { geometry { geo_ref { renderable_ref: "cas://vis" } } }
              }
            }
          }
          named_geometries {
            key: "custom_kind"
            value {
              named_geometries {
                key: "mesh_0"
                value {
                  geometry { geo_ref { exact_geometry_ref: "cas://exact" } }
                }
              }
            }
          }
          named_geometries {
            key: "empty_kind"
            value {}
          }
        }
      )pb"));
}

TEST(LinkBuilderTest, WithCollisionAcceptsGeoTransformedGeometry) {
  const Link link = LinkBuilder::WithCollision(
      MakeTransformedSphere(0.25, Pose3d(Vector3d(1.0, 2.0, 3.0))));

  EXPECT_THAT(link, EqualsProto(R"pb(
                geometry_component {
                  named_geometries {
                    key: "Intrinsic_Collision"
                    value {
                      named_geometries {
                        key: "0"
                        value {
                          geometry {
                            inline_geometry_data {
                              exact_geometry {
                                primitive_set {
                                  primitives {
                                    shape { sphere { radius: 0.25 } }
                                    ref_t_shape {
                                      matrix4d {
                                        rows: 4
                                        cols: 4
                                        values: [ 1, 0, 0, 0 ]
                                        values: [ 0, 1, 0, 0 ]
                                        values: [ 0, 0, 1, 0 ]
                                        values: [ 0, 0, 0, 1 ]
                                      }
                                    }
                                  }
                                }
                              }
                            }
                          }
                          ref_t_shape {
                            matrix4d {
                              rows: 4
                              cols: 4
                              values: [ 1, 0, 0, 0 ]
                              values: [ 0, 1, 0, 0 ]
                              values: [ 0, 0, 1, 0 ]
                              values: [ 1, 2, 3, 1 ]
                            }
                          }
                        }
                      }
                    }
                  }
                }
              )pb"));
}

TEST(LinkBuilderTest, WithCollisionAcceptsProto) {
  const TransformedGeometryProto col_geo = ParseTextProtoOrDie(R"pb(
    geometry { geo_ref { exact_geometry_ref: "cas://col" } }
  )pb");

  const Link link = LinkBuilder::WithCollision(col_geo);

  EXPECT_THAT(
      link, EqualsProto(R"pb(
        geometry_component {
          named_geometries {
            key: "Intrinsic_Collision"
            value {
              named_geometries {
                key: "0"
                value {
                  geometry { geo_ref { exact_geometry_ref: "cas://col" } }
                }
              }
            }
          }
        }
      )pb"));
}

TEST(LinkBuilderTest, WithVisualAcceptsGeoTransformedGeometry) {
  const Link link =
      LinkBuilder::WithVisual(MakeTransformedCenteredBox(0.2, 0.2, 0.2));

  EXPECT_THAT(
      link, EqualsProto(R"pb(
        geometry_component {
          named_geometries {
            key: "Intrinsic_Visual"
            value {
              named_geometries {
                key: "0"
                value {
                  geometry {
                    inline_geometry_data {
                      exact_geometry {
                        primitive_set {
                          primitives {
                            shape { box { size { x: 0.2 y: 0.2 z: 0.2 } } }
                            ref_t_shape {
                              matrix4d {
                                rows: 4
                                cols: 4
                                values: [ 1, 0, 0, 0 ]
                                values: [ 0, 1, 0, 0 ]
                                values: [ 0, 0, 1, 0 ]
                                values: [ 0, 0, 0, 1 ]
                              }
                            }
                          }
                        }
                      }
                    }
                  }
                  ref_t_shape {
                    matrix4d {
                      rows: 4
                      cols: 4
                      values: [ 1, 0, 0, 0 ]
                      values: [ 0, 1, 0, 0 ]
                      values: [ 0, 0, 1, 0 ]
                      values: [ 0, 0, 0, 1 ]
                    }
                  }
                }
              }
            }
          }
        }
      )pb"));
}

TEST(LinkBuilderTest, WithVisualAcceptsProto) {
  const TransformedGeometryProto vis_geo = ParseTextProtoOrDie(R"pb(
    geometry { geo_ref { renderable_ref: "cas://vis" } }
  )pb");

  const Link link = LinkBuilder::WithVisual(vis_geo);

  EXPECT_THAT(
      link, EqualsProto(R"pb(
        geometry_component {
          named_geometries {
            key: "Intrinsic_Visual"
            value {
              named_geometries {
                key: "0"
                value { geometry { geo_ref { renderable_ref: "cas://vis" } } }
              }
            }
          }
        }
      )pb"));
}

// JointBuilder creates revolute, prismatic, and fixed joints with optional
// limits and inboard/outboard transforms.
TEST(JointBuilderTest, RevolutePopulatesKinematicsFields) {
  const Joint joint = JointBuilder::Revolute(Vector3d::UnitY())
                          .WithSystemLimits(-1.5, 1.5)
                          .WithParentTInboard(Pose3d(Vector3d(0.0, 0.0, 0.5)))
                          .WithOutboardTChild(Pose3d(Vector3d(0.0, 0.0, 0.25)))
                          .Build();

  EXPECT_THAT(joint, EqualsProto(R"pb(
                kinematics_component {
                  motion_type: MOTION_TYPE_REVOLUTE
                  axis { x: 0.0 y: 1.0 z: 0.0 }
                  parent_t_inboard {
                    position { x: 0.0 y: 0.0 z: 0.5 }
                    orientation { x: 0.0 y: 0.0 z: 0.0 w: 1.0 }
                  }
                  outboard_t_child {
                    position { x: 0.0 y: 0.0 z: 0.25 }
                    orientation { x: 0.0 y: 0.0 z: 0.0 w: 1.0 }
                  }
                  system_limits { fixed_limits { lower: -1.5 upper: 1.5 } }
                }
              )pb"));
}

TEST(JointBuilderTest, PrismaticUsesUnitXDefaultAxis) {
  const Joint joint = JointBuilder::Prismatic().Build();

  EXPECT_THAT(joint, EqualsProto(R"pb(
                kinematics_component {
                  motion_type: MOTION_TYPE_PRISMATIC
                  axis { x: 1.0 y: 0.0 z: 0.0 }
                }
              )pb"));
}

TEST(JointBuilderTest, FixedSetsFixedMotionType) {
  const Joint joint = JointBuilder::Fixed().Build();

  EXPECT_THAT(joint, EqualsProto(R"pb(
                kinematics_component { motion_type: MOTION_TYPE_FIXED }
              )pb"));
}

// SceneObjectBuilder assembles links, joints, frames, raw entities, and
// collision rules with explicit parent names.
TEST(SceneObjectBuilderTest, BuildsEntityHierarchyWithExplicitParents) {
  const Entity raw_sensor = ParseTextProtoOrDie(R"pb(
    name: "cam"
    parent_name: "child_link"
    sensor {}
  )pb");

  const SceneObject scene_object =
      SceneObjectBuilder("robot")
          .AddRootLink("base_link")
          .AddJoint("j1", "base_link", JointBuilder::Revolute().Build(),
                    Pose3d(Vector3d(0.0, 0.0, 1.0)))
          .AddLink("child_link", "j1", {}, Pose3d(Vector3d(0.0, 0.0, 0.5)))
          .AddFrame("tool_frame", "child_link", Pose3d(Vector3d(0.1, 0.0, 0.0)),
                    /*is_attachment_frame=*/true)
          .AddEntity(raw_sensor)
          .Build();

  EXPECT_THAT(scene_object, EqualsProto(R"pb(
                name: "robot"
                entities {
                  name: "base_link"
                  link {}
                }
                entities {
                  name: "j1"
                  parent_name: "base_link"
                  parent_t_this {
                    position { x: 0.0 y: 0.0 z: 1.0 }
                    orientation { x: 0.0 y: 0.0 z: 0.0 w: 1.0 }
                  }
                  joint {
                    kinematics_component {
                      motion_type: MOTION_TYPE_REVOLUTE
                      axis { x: 0.0 y: 0.0 z: 1.0 }
                    }
                  }
                }
                entities {
                  name: "child_link"
                  parent_name: "j1"
                  parent_t_this {
                    position { x: 0.0 y: 0.0 z: 0.5 }
                    orientation { x: 0.0 y: 0.0 z: 0.0 w: 1.0 }
                  }
                  link {}
                }
                entities {
                  name: "tool_frame"
                  parent_name: "child_link"
                  parent_t_this {
                    position { x: 0.1 y: 0.0 z: 0.0 }
                    orientation { x: 0.0 y: 0.0 z: 0.0 w: 1.0 }
                  }
                  frame { is_attachment_frame: true }
                }
                entities {
                  name: "cam"
                  parent_name: "child_link"
                  sensor {}
                }
              )pb"));
}

TEST(SceneObjectBuilderTest, PopulatesCollisionExclusionRules) {
  const CollisionRules extra_rules = ParseTextProtoOrDie(R"pb(
    exclusion_rules {
      entity_pair {
        left_entity { entity_name: "a" }
        right_entity { entity_name: "c" }
      }
      is_excluded: true
    }
  )pb");

  const SceneObject scene_object =
      SceneObjectBuilder("robot")
          .ExcludeCollision("a", "b")
          .ExcludeCollision("a", "", /*is_excluded=*/false)
          .AddCollisionRules(extra_rules)
          .Build();

  EXPECT_THAT(scene_object, EqualsProto(R"pb(
                name: "robot"
                collision_rules {
                  exclusion_rules {
                    entity_pair {
                      left_entity { entity_name: "a" }
                      right_entity { entity_name: "b" }
                    }
                    is_excluded: true
                  }
                  exclusion_rules {
                    entity_pair { left_entity { entity_name: "a" } }
                    is_excluded: false
                  }
                  exclusion_rules {
                    entity_pair {
                      left_entity { entity_name: "a" }
                      right_entity { entity_name: "c" }
                    }
                    is_excluded: true
                  }
                }
              )pb"));
}

}  // namespace
}  // namespace intrinsic::scene_object
