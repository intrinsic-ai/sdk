<!--
Copyright 2026 Intrinsic Innovation LLC

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    https://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
-->
# Incompatible change flags for Bazel rules

This package holds the build flags that guard incompatible (breaking) changes to
the Bazel rules and macros of the Intrinsic SDK, such as `intrinsic_data`. This
page is the policy for those flags. It adapts Bazel's
[backward compatibility policy](https://bazel.build/release/backward-compatibility)
to Intrinsic SDK releases.

## Policy

*   Every incompatible change to a rule or macro is guarded by a boolean flag in
    this package named `incompatible_<new behavior>`.
*   `false` always selects the existing behavior and `true` always selects the
    new (breaking) behavior. Name the flag after the new behavior, for example
    `incompatible_disallow_foo`. Do not name it after the behavior that is going
    away, for example `incompatible_allow_deprecated_foo`.
*   Every flag is listed in the [flag list](#flags) with its timeline and a
    migration recipe, and has a tracking issue. Each step of its lifecycle is
    announced in the release notes.
*   A flag is temporary. It exists to give users a migration window and is
    removed on the schedule below.

## Lifecycle

A release is an Intrinsic SDK release, for example 1.40.

| Step | Release | Flag | Behavior without user action |
| ---- | ------- | ---- | ---------------------------- |
| 0 | N (current) | Does not exist yet | Existing behavior |
| 1 | N + 1 | Added with default `false` | Existing behavior |
| 2 | N + 2 | Default flipped to `true` | New behavior. Setting the flag to `false` restores the existing behavior. |
| 3 | N + 3 | Removed, together with the existing behavior | New behavior only |

The releases in which the flag exists are the migration window. During the
migration window, builds can be changed so that they work with both values of
the flag. Set the flag to `true` to find out what needs to change, and migrate
before the flag is removed.

### Accelerated rollout

If it is appropriate to accelerate the rollout, step 1 can be skipped. The flag
is then introduced with default `true`, where setting it to `false` restores the
existing behavior, and is removed in the following release. Use this when the
usual migration window is not justified, for example because the existing
behavior has few known users or is harmful to keep. The release notes for the
flag addition must describe the change as breaking.

## Setting a flag

Flags are Bazel build settings and are set on the command line or in a
`.bazelrc` file:

```bash
bazel build --//bazel/flags:incompatible_foo=false //...
```

From another Bazel module, prefix the label with the name of the repository that
provides these rules, for example `@ai_intrinsic_sdks`.

## Using a flag in a rule

A flag sets the default value of an attribute of the rule whose behavior
changes. The rule implementation reads the attribute.

If individual targets must not adjust the value, make the attribute private:

```starlark
load("@bazel_skylib//rules:common_settings.bzl", "BuildSettingInfo")

def _my_rule_impl(ctx):
    if ctx.attr._incompatible_foo[BuildSettingInfo].value:
        # New behavior.
        ...

my_rule = rule(
    implementation = _my_rule_impl,
    attrs = {
        "_incompatible_foo": attr.label(
            default = Label("//bazel/flags:incompatible_foo"),
        ),
    },
)
```

If the rule allows individual targets to adjust the value, make the attribute
public and give it the name of the flag. Targets that do not set the attribute
follow the flag. This requires a `config_setting` named
`incompatible_foo_enabled` next to the flag that matches when the flag is
`true`:

```starlark
def _my_rule_initializer(incompatible_foo = None, **_kwargs):
    if incompatible_foo == None:
        incompatible_foo = select({
            Label("//bazel/flags:incompatible_foo_enabled"): True,
            "//conditions:default": False,
        })
    return {"incompatible_foo": incompatible_foo}

def _my_rule_impl(ctx):
    if ctx.attr.incompatible_foo:
        # New behavior.
        ...

my_rule = rule(
    implementation = _my_rule_impl,
    attrs = {
        "incompatible_foo": attr.bool(),
    },
    initializer = _my_rule_initializer,
)
```

A public attribute is removed together with its flag. Targets that set it must
remove it before then.

A `bool` attribute cannot tell whether a target set it, so the public form
relies on a rule `initializer` to apply the flag when the attribute is omitted.
Bazel still classifies `initializer` as experimental: it belongs to the rule
extensions API behind `--experimental_rule_extension_api`, which is enabled by
default. In practice it is unlikely to be removed without a migration path,
because `rules_cc` (for example
[`cc_binary`](https://github.com/bazelbuild/rules_cc/blob/77c8f40af40191024cd39703cc768e4231e92491/cc/private/rules_impl/cc_binary.bzl#L31))
and `rules_java` require it.

## Changing a flag

To add a flag:

1.  Add a `bool_flag` named `incompatible_<new behavior>` to the `BUILD` file of
    this package with `build_setting_default = False`, or `True` for an
    [accelerated rollout](#accelerated-rollout).
1.  Use the flag as the default of a rule attribute as described in
    [Using a flag in a rule](#using-a-flag-in-a-rule). Error messages caused by
    the new behavior name the flag and say how to migrate.
1.  Add the flag to the [flag list](#flags) and update the documentation of the
    affected rule.
1.  Announce the flag in the release notes as `RELNOTES[DEPRECATED]=<reason>`
    (or `RELNOTES[BREAKING]=<reason>` for an accelerated rollout), and file
    tracking issues for flipping the default and for removing the flag.

To flip a flag, change `build_setting_default` to `True`, update the
[flag list](#flags), and announce the breaking change in the release notes.

To remove a flag, delete the flag, its `config_setting`, the attributes that
follow it, and the existing behavior that it guarded. Update its entry in the
[flag list](#flags) with the release it was removed in and announce the removal
in the release notes.

## Flags

*   `incompatible_disallow_exclude_data_from_bundle`
    *   **New behavior (`true`):** `intrinsic_data` fails if
        `exclude_data_from_bundle` is set. Targets can adjust the value with
        the attribute of the same name.
    *   **Added:** 1.40
    *   **Default `true`:** 1.40 (accelerated)
    *   **Removed:** 1.41 (intended)
    *   **Migration:** Remove `exclude_data_from_bundle` so that the referenced
        files are included in the bundle.
*   `incompatible_disallow_installed_assets_resolver`
    *   **New behavior (`true`):** `intrinsic_http_image` does not use
        `InstalledAssetsResolver` to resolve `google.protobuf.Any` messages from
        the InstalledAssets service. Targets can adjust the value with the
        attribute of the same name.
    *   **Added:** 1.40
    *   **Default `true`:** 1.41 (intended)
    *   **Removed:** 1.42 (intended)
    *   **Migration:** Ensure HTTP clients use Binary serialization for
        `google.protobuf.Any` messages that the Asset or ProtoRegistry service
        does not know about.
