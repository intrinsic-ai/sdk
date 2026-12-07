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

// Binary solutiongen writes the solution proto of a locally built solution to a file.
//
//	Nothing is uploaded, so the file is a preview that is good for comparing solutions but
//	cannot be deployed.
package main

import (
	"context"
	"flag"
	"fmt"
	"path/filepath"

	log "github.com/golang/glog"

	"intrinsic/assets/build_defs/offline"
	"intrinsic/production/intrinsic"
	"intrinsic/util/proto/protoio"

	assetpb "intrinsic/assets/build_defs/asset_go_proto"
)

var (
	manifest = flag.String("manifest", "", "Path to the LocalSolution textproto of the solution. Asset bundles and instance configs are resolved relative to its directory.")
	output   = flag.String("output", "", "Path to write the binary Solution proto to.")
)

func writeSolution(ctx context.Context, manifestPath, outputPath string) error {
	localSolution := &assetpb.LocalSolution{}
	if err := protoio.ReadTextProto(manifestPath, localSolution); err != nil {
		return fmt.Errorf("read solution manifest %q: %w", manifestPath, err)
	}
	solutionDeployment, err := offline.SolutionDeployment(ctx, localSolution, offline.WithBaseDir(filepath.Dir(manifestPath)))
	if err != nil {
		return fmt.Errorf("process solution manifest %q: %w", manifestPath, err)
	}
	if err := protoio.WriteBinaryProto(outputPath, solutionDeployment.GetSolution(), protoio.WithDeterministic(true)); err != nil {
		return fmt.Errorf("write solution to %q: %w", outputPath, err)
	}
	return nil
}

func main() {
	intrinsic.Init()

	if *manifest == "" || *output == "" {
		log.Exit("--manifest and --output are required")
	}
	if err := writeSolution(context.Background(), *manifest, *output); err != nil {
		log.Exitf("Failed to write solution: %v", err)
	}
}
