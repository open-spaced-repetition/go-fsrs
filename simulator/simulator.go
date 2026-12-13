// Package simulator simulates spaced-repetition review flows over synthetic
// card decks, reporting workload and retention outcomes for a given scheduler
// configuration. It ports the simulator from fsrs-rs (src/simulation.rs) to Go.
//
// This package currently provides the simulation configuration and result
// types; the simulation loop arrives in a follow-up change.
package simulator
