// Package chaos injects failures into running environments (ADR-0012, ADR-0034).
//
// Every fault is a helper container labelled envforge.chaos: network faults run
// agent.py inside the node's network namespace, process faults (pause, kill)
// drive the Docker CLI. A helper reverts its fault after its duration or when
// stopped, so `heal` is just "stop the helpers" and faults never outlive envforge.
package chaos
