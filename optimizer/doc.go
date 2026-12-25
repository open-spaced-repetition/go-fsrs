// Package optimizer fits FSRS-6 parameters from review histories.
//
// The optimizer implements the same 21-weight FSRS-6 model used by
// github.com/open-spaced-repetition/go-fsrs/v4 and returns parameters that can
// be copied into fsrs.Parameters.W. Training uses a scalar reverse-mode
// analytic gradient pass; numerical differentiation is only used by tests as
// an oracle.
//
// Scalar evaluation inside this package uses polynomial Exp/Log approximations
// instead of bit-exact math.Exp/math.Log: Exp has relative error <= 1e-11
// on [-64, 64] and Log has absolute error <= 1e-12*max(1, |log x|) on
// [2^-64, 2^65), with exact math fallback outside those domains. The root
// package remains exact. Comparing values between this package and the
// root package should therefore use a scaled tolerance (tolerance *
// max(1, |a|, |b|), with tolerance 1e-9 or looser), not exact float
// equality.
//
// An experimental SIMD training path (portable simd, GOEXPERIMENT=simd
// on Go 1.27+) computes batch gradients with f32 lanes; results from
// that path need not be bit-identical to the scalar path above (lane
// gradients are tested to a 1e-4 scaled tolerance, losses to 1e-5;
// end-to-end trained parameters differed by at most 5e-3 (scaled) on
// the measured tiny dataset; cancellation-fallback groups recompute
// bit-exactly with the scalar kernel). Default builds are unaffected.
//
// Each FSRSItem is a card prefix: the last review is the observation being
// scored, and the preceding reviews are its history.
// Pass the items of one card consecutively, shortest history first, as
// GroupRevlogByCard returns them: training then replays each card once per
// epoch, and evaluation replays it once per block of items it falls in.
// Other orders are valid but slower, and train slightly different
// parameters.
//
// A dataset needs at least 8 prepared items to leave the default-parameter
// fallback and at least 64 training items for a full fit. The snippet below
// shows the input and result shapes:
//
//	import (
//		fsrs "github.com/open-spaced-repetition/go-fsrs/v4"
//		"github.com/open-spaced-repetition/go-fsrs/v4/optimizer"
//	)
//
//	item := optimizer.FSRSItem{Reviews: []optimizer.FSRSReview{
//		{Rating: 3, DeltaT: 0},
//		{Rating: 3, DeltaT: 1},
//		{Rating: 4, DeltaT: 3},
//	}}
//	items := make([]optimizer.FSRSItem, 0, 100)
//	for i := 0; i < 100; i++ {
//		items = append(items, item)
//	}
//
//	config := optimizer.DefaultTrainingConfig()
//	result, err := optimizer.ComputeParameters(optimizer.ComputeParametersInput{
//		TrainSet: items,
//		Config:   &config,
//	})
//	if err != nil {
//		panic(err)
//	}
//
//	p := fsrs.DefaultParam()
//	copy(p.W[:], result.Parameters)
//	p.EnableShortTerm = config.EnableShortTerm
//	scheduler := fsrs.NewFSRS(p)
package optimizer
