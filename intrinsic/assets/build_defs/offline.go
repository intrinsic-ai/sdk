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

// Package offline does processing of solutions for other rules that intend to
// do logic on the solution in at build time.
package offline

import (
	"context"
	"fmt"
	"path/filepath"

	"intrinsic/assets/build_defs/assetprocessor"
	"intrinsic/assets/bundle"
	"intrinsic/assets/imagetransfer"
	"intrinsic/assets/referenceddata"
	"intrinsic/assets/scene_objects/gzfprocessor"
	"intrinsic/assets/services/bundleimages"
	"intrinsic/assets/throttle"

	assetpb "intrinsic/assets/build_defs/asset_go_proto"
	solutiondeploymentpb "intrinsic/assets/proto/v1/solution_deployment_go_proto"
)

type options struct {
	baseDir string
}

// Option configures offline processing.
type Option func(*options)

// WithBaseDir provides the base directory for resolving relative paths in LocalSolution.
func WithBaseDir(baseDir string) Option {
	return func(o *options) {
		o.baseDir = baseDir
	}
}

// SolutionDeployment builds the solution deployment described by the given
// local solution, as deploying it would, but without uploading any artifacts
// or contacting a backend.
//
// Image and data references therefore carry content digests but point at no
// registry or storage.
func SolutionDeployment(ctx context.Context, localSolution *assetpb.LocalSolution, opts ...Option) (*solutiondeploymentpb.SolutionDeployment, error) {
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}
	processingLimiter := throttle.NewConcurrencyLimiter(throttle.LocalProcessingConcurrency)
	rdProcessor := referenceddata.NewProcessor(nil, nil, referenceddata.WithDryRun(true))
	proc := &assetprocessor.Processor{
		Processor: bundle.Processor{
			ImageProcessor: bundleimages.CreateImageProcessor(imagetransfer.NoOpTransferer{RegistryURI: "fake.io/"}),
			GZFProcessor: gzfprocessor.New(rdProcessor,
				gzfprocessor.WithRewrite(false),
				gzfprocessor.WithConcurrencyLimiter(processingLimiter),
			),
			ReferencedDataProcessor: rdProcessor,
		},
		PathResolver: func(path string) (string, error) {
			return filepath.Join(o.baseDir, path), nil
		},
		ConcurrencyLimiter: processingLimiter,
	}
	solutionDeployment, err := proc.Process(ctx, localSolution)
	if err != nil {
		return nil, fmt.Errorf("failed to process solution: %w", err)
	}
	return solutionDeployment, nil
}
