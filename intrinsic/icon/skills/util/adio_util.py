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

"""Helpers for resolving ADIO blocks to ICON parts.

Python equivalent of `intrinsic/icon/skills/util/adio_util.h`.
"""

from collections.abc import Sequence
import dataclasses

from intrinsic.icon.proto.v1 import service_pb2


@dataclasses.dataclass(frozen=True)
class BlockTypeOptions:
  """Selects which ADIO block types `get_block_to_part_name_map` maps."""

  digital_in: bool = False
  digital_out: bool = False
  analog_in: bool = False
  analog_out: bool = False


def _add_block_to_map(
    part_name: str, block_name: str, block_to_part_name: dict[str, str]
) -> None:
  """Maps `block_name` to `part_name`, rejecting duplicate block names."""
  if block_name in block_to_part_name:
    raise ValueError(
        f"Block '{block_name}' cannot be mapped to part '{part_name}'. It is"
        f" already mapped to part '{block_to_part_name[block_name]}'. Please"
        " check the ICON part configuration."
    )
  block_to_part_name[block_name] = part_name


def get_block_to_part_name_map(
    part_names: Sequence[str],
    config: service_pb2.GetConfigResponse,
    block_type_options: BlockTypeOptions,
) -> dict[str, str]:
  """Returns a map of ADIO block names to ICON part names.

  The map is based on the provided ADIO part names and robot config.

  The function takes a list of ADIO `part_names`, the robot config
  and `BlockTypeOptions` as input. `BlockTypeOptions` specifies which types of
  blocks to include in the map (digital input, digital output, analog input,
  analog output).

  The function returns a map of block names to part names. The block names are
  the names of the ADIO blocks as configured in the ICON part configuration.
  The part names are the names of the ICON parts that contain the ADIO blocks.

  Args:
    part_names: ADIO part names, e.g.
      `IconResolvedDependency.get_adio_part_names()`.
    config: The robot config, e.g. `icon_api.Client.get_config()`.
    block_type_options: Which types of blocks to include in the map.

  Returns:
    A dict from block name to part name.

  Raises:
    ValueError: If `part_names` contains any ICON parts that are not present in
      the robot config, or if the ICON parts do not have configured IO signals.
      Also if the parts contain any ADIO blocks that have the same name as
      another ADIO block.
  """
  part_configs = {
      part_config.name: part_config for part_config in config.part_configs
  }
  block_to_part_name: dict[str, str] = {}

  for part_name in part_names:
    part_config = part_configs.get(part_name)
    if part_config is None:
      raise ValueError(f"Part '{part_name}' not found in robot part config.")
    if not part_config.generic_config.HasField("adio_config"):
      raise ValueError(
          f"Part '{part_name}' does not have configured IO signals."
      )
    adio_config = part_config.generic_config.adio_config
    # Add all selected blocks to the map, checking for duplicates.
    if block_type_options.digital_in:
      for block_name in adio_config.digital_input_blocks:
        _add_block_to_map(part_name, block_name, block_to_part_name)
    if block_type_options.digital_out:
      for block_name in adio_config.digital_output_blocks:
        _add_block_to_map(part_name, block_name, block_to_part_name)
    if block_type_options.analog_in:
      for block_name in adio_config.analog_input_blocks:
        _add_block_to_map(part_name, block_name, block_to_part_name)
    if block_type_options.analog_out:
      for block_name in adio_config.analog_output_blocks:
        _add_block_to_map(part_name, block_name, block_to_part_name)

  return block_to_part_name
