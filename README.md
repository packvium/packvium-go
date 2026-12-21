# Packvium for Go

Deterministic 3D cartonization and container packing in Go, with exact integer geometry and
no dependencies beyond the standard library.

Packvium for Go is a full reimplementation of Packvium, not a binding over another engine.
It accepts the same requests as every Packvium engine. Python, PHP, Java, .NET and Go return identical results at the same version; Rust and JavaScript return a valid answer at or above the objective floor.
The reference engine is the Python package, `packvium`; every release of this module is
checked against its results byte for byte.

> **Version 1.14.0.** This release corresponds to Packvium 1.14.0 in the other languages, and
> it was checked against the 1.14.0 conformance corpus: every packing request, every commerce
> case, the execution plan and operational artifact of every expected result, every structured
> request error, every plan-revision case and every result-validation case. Field names, status
> codes and the objective vector stay the same for all of 1.x. A release can still change what
> an answer reports: 1.13.0 refuses a fractional number in a commerce policy value or request
> context, and an execution plan whose ticks or scores are not exact integers, so read the
> [changelog](CHANGELOG.md) before you upgrade.

## Contents

- [Install](#install)
- [Quick start](#quick-start)
- [Packing with domain objects](#packing-with-domain-objects)
- [The JSON request API](#the-json-request-api)
- [Errors](#errors)
- [Constraints and objectives](#constraints-and-objectives)
- [The optimality bound and gap](#the-optimality-bound-and-gap)
- [Boxes cut to measure, flat bags and stacking groups](#boxes-cut-to-measure-flat-bags-and-stacking-groups)
- [Pallet overhang, gusseted bags and currency](#pallet-overhang-gusseted-bags-and-currency)
- [The money ceiling, the measure grammar and the hull cap](#the-money-ceiling-the-measure-grammar-and-the-hull-cap)
- [Placement ids and rotations](#placement-ids-and-rotations)
- [Nested packing](#nested-packing)
- [Solver profiles](#solver-profiles)
- [Commerce](#commerce)
- [Execution plans](#execution-plans)
- [Operator locks](#operator-locks)
- [Operational artifacts](#operational-artifacts)
- [Validating a result](#validating-a-result)
- [Fixed placements and plan revisions](#fixed-placements-and-plan-revisions)
- [Weight rebalancing](#weight-rebalancing)
- [Scenarios, recommendations and holdout replay](#scenarios-recommendations-and-holdout-replay)
- [Examples](#examples)
- [Command line](#command-line)
- [Determinism](#determinism)
- [Differences from the Python engine](#differences-from-the-python-engine)
- [Versions and milestones](#versions-and-milestones)
- [Testing](#testing)

## Install

```bash
go get github.com/packvium/packvium-go@v1.14.0
```

Go 1.13 or newer. The module is checked on a real Go 1.13 toolchain, so projects that
cannot upgrade their compiler can still use it. There are no third-party dependencies.

## Quick start

```go
package main

import (
	"fmt"
	"log"

	"github.com/packvium/packvium-go/algorithm"
	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/packer"
)

func main() {
	bookSize, _ := domain.DimensionsOf("210", "140", "30", "mm")
	boxSize, _ := domain.DimensionsOf("400", "300", "250", "mm")
	spec := domain.NewItemSpec("book", bookSize)
	spec.Quantity = 4
	book, err := domain.NewItem(spec)
	if err != nil {
		log.Fatal(err)
	}
	box, err := domain.NewContainer(domain.ContainerSpec{ID: "box", InnerDimensions: boxSize})
	if err != nil {
		log.Fatal(err)
	}
	balanced, _ := config.New(config.Default(config.Balanced))
	result, err := packer.New(balanced, algorithm.NoExtensions()).Pack([]*domain.Item{book}, []*domain.Container{box})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result.Status) // feasible
	for _, container := range result.Containers {
		for _, placement := range container.Placements() {
			// Coordinates are exact ticks: 1/16000 mm.
			fmt.Println(placement.Instance().ID(), placement.Position().X(), placement.Rotation())
		}
	}
}
```

## Packing with domain objects

The snippets from here on leave out the `if err != nil` checks to stay short; every call
that can fail returns an `error` as its last value.

Every value object is immutable: a `*Spec` struct describes an item or container, the
`New...` constructor validates it, and what comes back exposes only accessors. Lengths and
weights are parsed from text, so fractional inches are stored exactly, without rounding to
millimetres:

```go
mugSize, err := domain.DimensionsOf("4", "4", "5", "in")
weight, err := units.ParseWeight(units.TextQuantity("12 oz"), "g", units.Nearest)

mug := domain.NewItemSpec("mug", mugSize)
mug.Weight, mug.Quantity, mug.KeepUpright = weight, 2, true

payload, err := units.ParseWeight(units.TextQuantity("20 kg"), "g", units.Nearest)
box, err := domain.NewContainer(domain.ContainerSpec{
	ID: "box-m", InnerDimensions: boxSize, MaxPayload: &payload, CostMinor: 180,
})
```

`packer.New(cfg, extensions).Pack(items, containers)` returns a `*result.PackingResult`:
`Status` (such as `optimal`, `feasible`, `best_found` or `infeasible`), the packed
`Containers` with their placements, `Unpacked` with a reason code for every item left out,
and `Score`, the objective vector. `config.Default(profile)` gives the options for one of the
`config.Fast`, `config.Balanced`, `config.Quality` and `config.ExactSmall` profiles
([Solver profiles](#solver-profiles)); change fields on it, then call `config.New`.
`serialization.EncodeResult(result, "mm", "g")` turns the result into the JSON form every
engine shares. [`examples/basic`](examples/basic) is the whole program.

## The JSON request API

The same request every other Packvium engine takes can be packed without building domain
objects. Decode it with `encoding/json` into `map[string]interface{}` and pass it to
`serialization.Pack`; the result is the same JSON-shaped map the other engines return.

```go
var request map[string]interface{}
err := json.Unmarshal([]byte(`{
  "configuration": {"solver_profile": "balanced", "time_limit_ms": 60000},
  "items": [{"id": "book", "quantity": 4, "weight": "450 g",
             "dimensions": {"length": "210", "width": "140", "height": "30"}}],
  "containers": [{"id": "box",
                  "inner_dimensions": {"length": "400", "width": "300", "height": "250"}}]
}`), &request)
if err != nil {
	log.Fatal(err)
}
result, err := serialization.Pack(request)
if err != nil {
	log.Fatal(err) // a malformed request, refused with a message naming the problem
}
fmt.Println(result["status"]) // feasible
```

A request that breaks one of the rules below is refused before any search runs;
[Errors](#errors) shows what comes back and how to read it. Every number below the minimum
the request schema gives it, and every negative length or weight, is refused this way.

The request schema closes `configuration` and its `effort_budget`, and so does the engine: a
key they do not declare is refused with reason `not_allowed` and its own pointer, never
ignored, so a misspelt `profile` for `solver_profile` or `top_k` for `alternatives` no longer
runs on defaults. When several keys are unknown, the first in code point order is named.
`parallel` is refused the same way: running starts concurrently is an execution setting, not
part of the request. Every closed vocabulary of the schema is checked the same way: an unknown
`objective`, `configuration.solvers` name, output or dimensional-weight unit code,
`allowed_rotations` code, `shape_type`, `ground_contact_rule` or `access_directions` wall is
`not_allowed` with its pointer. `units` is closed as well: a key other than `length` is
`not_allowed` at `/units/<key>`, so `{"length": "cm", "weight": "kg"}` is refused rather than
read with bare weights in grams. `keep_upright`, `stackable`, `must_be_on_floor` and
`configuration.require_placement_coordinates` take only `true`, `false` or `null`: anything
else, `"no"` or `0` included, is `wrong_type`, `must be a boolean`, at its pointer. `units` must
be an object, and a `units.length` outside its list is `invalid_unit`; `null` for
`units.length`, `output.length_unit` or `output.weight_unit` means the default. Output and
dimensional-weight units must be one of the
lower-case codes, and `ticks` is not one; a measure's own unit (`units.length`, `"10 cm"`,
`{"unit": " KG "}`) is matched ignoring case and surrounding space. A `nesting_height` not below the item's own height is
`invalid_value` at its pointer. With no `output` block, a result is written in the request's
`units.length`, spelt as its schema code.

Every engine admits a request under the same ceilings. A length past 2^53 - 1 ticks, or a box
whose sides enclose more than 10^30 cubic ticks, is `above_maximum` at its pointer. A weight,
and every item's weight times its quantity plus the heaviest container tare, may be at most
2^63 - 1 ticks; a weight written as a JSON number past 2^53 - 1 must be written as a string
instead. A side that reads as zero ticks is `invalid_value`, `must be positive` (a cut-to-measure
step keeps its own rule, and `outer_allowance` may be zero). An obstacle box, and each of its
`additional_boxes`, must lie inside its container, or it is `invalid_value`,
`lies outside inner_dimensions`, at that box's pointer; an obstacle `origin` that is not an
object is `wrong_type`, a null `origin` or coordinate is zero, and a null `additional_boxes`
is empty. Below the ceilings every area and volume is computed exactly, kilometre-scale
containers included. `Packer.Pack` holds a request built from domain objects to the same
ceilings, with the same reason and pointer, wherever the domain types can hold the value at
all; a constructor refuses the rest as the object is built.

```go
_, err = serialization.Pack(map[string]interface{}{
	"configuration": map[string]interface{}{"profile": "balanced"},
	"items":         []interface{}{},
	"containers":    []interface{}{},
})
var refusal *domain.InvalidRequestError
if errors.As(err, &refusal) {
	fmt.Println(refusal.Reason, refusal.Field) // not_allowed /configuration/profile
	fmt.Println(refusal)                       // invalid_request: /configuration/profile: is not a known field
}
```

A request built from domain objects is held to the same rules. A constructor that refuses
its own value (`domain.NewItem`, `domain.NewContainer`, `config.New`, a measure) returns a
`*domain.ObjectRefusal` whose `Reason` is the schema's reason for the value and whose message
is the detail alone, because the object does not yet know where in a request it will sit.
`Packer.PackWithFixedPlacements` then checks the whole request in the JSON order and refuses
with the JSON path's `*domain.InvalidRequestError`, field and message included: a quantity or
count past 2^53 - 1, an empty stacking group name, a repeated id, a fixed placement whose
container instance is below 1.

Numbers decoded by `encoding/json` are `float64`, which cannot hold integers above 2^53
exactly; quantities, dimensions and weights in a request are small or written as strings,
and the `cmd/packvium` program decodes every integer exactly.
[`examples/serialization`](examples/serialization) shows the contract, and which mistakes
are refused and which are ignored.

## Errors

A request that no engine may answer is refused, before anything is solved, with a
`*domain.InvalidRequestError`, returned as the `error`. It names the problem instead of
describing it:

```go
_, err := serialization.Pack(map[string]interface{}{
	"items": []interface{}{map[string]interface{}{"id": "box", "quantity": 0,
		"dimensions": map[string]interface{}{"length": "50", "width": "50", "height": "50"}}},
	"containers": []interface{}{map[string]interface{}{"id": "carton",
		"inner_dimensions": map[string]interface{}{"length": "100", "width": "100", "height": "100"}}},
})
var refusal *domain.InvalidRequestError
if errors.As(err, &refusal) {
	fmt.Println(refusal.Code)   // invalid_request
	fmt.Println(refusal.Reason) // below_minimum
	fmt.Println(refusal.Field)  // /items/0/quantity -- a JSON Pointer into your request
	fmt.Println(refusal)        // invalid_request: /items/0/quantity: must be at least 1
}
```

`Reason` is one of `missing_field`, `wrong_type`, `below_minimum`, `above_maximum`,
`negative_measure`, `invalid_unit`, `duplicate_id`, `not_allowed` or `invalid_value`, the list
`domain.RequestErrorReasons` holds. `Field` is an RFC 6901 JSON Pointer: `~1` stands for `/`
and `~0` for `~` inside a key, and `""` means the request as a whole, whose message is then
`invalid_request: <detail>`. `Detail` is the rule in words. The message is the same in every
Packvium engine. Branch on `Reason` and `Field`, and show the message to a person.

Go has no separate type for a fixed-placement refusal, where Python has a
`FixedPlacementError` subclass: it is the same `*domain.InvalidRequestError`, with `Code`
`invalid_fixed_placement` (`domain.InvalidFixedPlacementCode`), and `IsFixedPlacementError()`
reports it. Its message is `invalid_fixed_placement: <detail>`, without the field. The reason
is `malformed` (`Field` points at the bad value), `invalid_value` (a `placement_id` that is not
the one the entry's own fields spell, or a signed orientation on an item that is not a
`convex_hull`) or `cannot_hold` (the fixed items are not a valid packing on their own, and
`Field` is `/fixed_placements`).

A request that breaks several rules reports the first one, in a fixed order that does not
depend on how the request was written: an unsupported field, then `units`, `output`,
`currency`, `configuration`, each item, the item ids, each container, the container ids and
the fixed placements. A field or combination this engine does not implement returns a
`*serialization.UnsupportedFeatureError` before any request error. It carries no code, reason
or field: its message starts `unsupported_feature:` and names what is refused. Every field the
schema names is implemented, so only combinations with no defined meaning reach it, such as a
`pallet_overhang_limit` beside `axles` (`container.pallet_overhang_limit+axles`).

An unknown `objective`, access direction or `configuration.solvers` name in a JSON request is
refused with reason `not_allowed` and the JSON Pointer of the bad value. Built in Go, the same
mistakes keep their own types: `*algorithm.UnknownObjectiveError`,
`*domain.InvalidDirectionError` and `*algorithm.UnknownSolverError`. `*policy.PolicyError` is a
policy the engine cannot honour exactly as written. A constructor's own refusal is a
`*domain.ObjectRefusal`, as [The JSON request API](#the-json-request-api) describes.

The commerce functions return a `*commerce.InputError` for a tariff document or quote request
that is not well formed; see [Commerce](#commerce).
[docs/ERRORS.md](https://github.com/packvium/packvium-python/blob/v1.13.0/docs/ERRORS.md)
lists every reason, the order and how to handle each case.

A request that is valid but does not fit completely is not an error: the result lists what
was left out, and why, in `unpacked_items`. [`examples/errors`](examples/errors) turns each
kind into the response a web handler would send.

## Constraints and objectives

Most packing rules are fields on `domain.ItemSpec` and `domain.ContainerSpec`:

```go
paint.KeepUpright = true                                // never tipped over
glass.MustBeOnFloor, glass.MaxTopLoad = true, &topLoad  // nothing heavier than topLoad on it
cake.Stackable = false                                  // nothing on it at all
bleach.Tags, bleach.IncompatibleTags = []string{"hazmat"}, []string{"food"}
```

Weight and payload limits, allowed rotations, minimum support ratio, clearance, obstacles,
axle loads, stop order on multi-stop routes and container doors (`AccessDirections`) work
the same way. A rule with no field is a custom `constraint.PlacementConstraint`, registered
through `algorithm.ExtensionsWithConstraints`; [`examples/extensions`](examples/extensions)
shows one, and why a rule every caller must obey belongs in the request instead. A request's
`policy` block compiles into the same constraint pipeline, so an illegal placement is
refused during the search rather than filtered out afterwards.

An objective decides what "best" means. There are seven: `default`, `lowest_cost`,
`shipping_cost`, `lowest_landed_cost`, `open_dimension_height`, `maximum_value` and
`maximum_volume`. `maximum_volume` ranks the share of the requested volume left behind ahead
of the number of pieces, the way container-loading benchmarks are scored: where `default`
keeps many small items, it keeps the one large item that fills more space.

```go
options := config.Default(config.Balanced)
options.Objective = "lowest_cost"
cfg, err := config.New(options)
```

The score is a lexicographic vector of exact integers. Its first key is the number of items
left out, so no objective will leave an item behind to save money; under `maximum_volume` it
is the share of the requested volume left behind, and a complete answer still beats every
incomplete one. Every item that
is left out carries a reason code and a proof level:

```go
for _, left := range result.Unpacked {
	fmt.Println(left.Instance.ID(), left.Reason, left.Proof.Level)
}
```

[`examples/constraints`](examples/constraints) and [`examples/objectives`](examples/objectives)
build loads where each rule changes the answer, and so does each of the seven objectives.

With the default `MinimumSupportRatio` of 0 an item may stand above the floor with nothing
under it. Such a result ends its `Warnings` with one line, the same in every engine, so a
caller who never set the ratio is told:

```go
for _, warning := range result.Warnings {
	fmt.Println(warning)
	// unsupported_placements: 1 placement(s) rest on nothing above the container floor;
	// set configuration.minimum_support_ratio above 0 to require support
}
```

An item left out because no container of a fitting type is left reports
`container_inventory_exhausted`; one that overloads an axle wherever it stands alone reports
`axle_overloaded`. Both are `inferred`.

## The optimality bound and gap

Under every objective (`default`, `lowest_cost`, `shipping_cost`, `lowest_landed_cost`,
`maximum_value`, `open_dimension_height` and `maximum_volume`) every result, and every entry in `alternatives`, states how far its score can be from the best any packing of the request
could reach. The bound is computed once per pack from the request alone (every item,
fixed placements included, and every container type), before any solver runs, so whether a
result carries one never depends on the solver that won or on the clock.

- `optimality.lower_bound` is the bound, in the result's own score order, through the first
  position the score misses, or the whole bound when it misses none. It proves that no
  packing obeying the request's rules scores better on that objective.
- `gap_key` is that first missed position, `absolute_gap` the score there minus the bound,
  and `relative_gap` the unreduced fraction `{"numerator": absolute_gap, "denominator":
  bound}`, left out when the bound there is 0. A gap is an upper limit on what a longer
  search could gain, not a claim that the gain exists.
- A complete result whose score attains the bound on every position has no gap: it is
  `status: optimal` with `optimality.code: proven_optimal`, and nothing else is. Exhausting
  `exact_small` no longer makes a result `optimal` on its own.
- Each objective reads the bound in its own score order. `maximum_value` adds the least value
  any packing leaving that many items behind must forgo, `open_dimension_height` the least
  summed stack height, and `maximum_volume` the least unpacked share of the requested volume;
  each is computed in O(t log t + c) for t item types and c container types.
- `shipping_cost` and `lowest_landed_cost` add the least billed weight, or the least carrier
  charge, of any packing that opens that many containers and leaves that many items behind.
  Every opened container bills at least the larger of its tare and its dimensional weight
  (its declared outer size, else its inner size; 0 for a bag, whose package can be smaller),
  and at least its tare plus what it carries. For the landed charge, a container reaches only
  the rate-table brackets its own floor fits in, and each bracket carries at most its weight
  less the tare, its payload limit and what fits its usable volume and `max_items`; the bound
  is the largest of the cheapest reachable charges over the opened containers and the cheapest
  fractional cover of the placed weight and of the placed count. It is computed exactly, in
  O(c b t + c b log(c b)) for c container types, b brackets each and t item types.
- The fields are withheld, and the request is still answered, for a custom solution scorer
  (`packer.NewWith`), a made-to-measure container, a weight-priced objective whose containers
  cannot carry a packing that attains the count bound at any price, or a request whose sums pass
  the declared ceiling. (A weight-priced objective without `dimensional_weight_divisor` is
  refused, not answered.) An absent `lower_bound` makes no claim either
  way.

```go
var request map[string]interface{}
err := json.Unmarshal([]byte(`{
  "items": [{"id": "book", "quantity": 4,
             "dimensions": {"length": "210", "width": "140", "height": "30"}}],
  "containers": [{"id": "box",
                  "inner_dimensions": {"length": "400", "width": "300", "height": "250"}}]
}`), &request)
if err != nil {
	log.Fatal(err)
}
result, err := serialization.Pack(request)
if err != nil {
	log.Fatal(err)
}
optimality := result["optimality"].(map[string]interface{})
fmt.Println(result["status"], result["score"]) // feasible [0 1 0 882400 840000]
fmt.Println(optimality["lower_bound"])         // [0 1 0 882400 117600]
fmt.Println(optimality["gap_key"], optimality["absolute_gap"], optimality["relative_gap"])
// 4 722400 map[denominator:117600 numerator:722400]
```

Eight 100 mm cubes in a 200 mm box attain their bound: that result is `optimal`, with
`lower_bound` `[0 1 0 0 1000000]` and no gap. In Go the same numbers come from
`algorithm.ObjectiveBoundForConfig` (or `algorithm.ObjectiveBoundFor` for an objective that is
not weight-priced) and `algorithm.StatementOf`.

```go
// The same books under shipping_cost, in a box with a 120 g tare.
err = json.Unmarshal([]byte(`{
  "configuration": {"objective": "shipping_cost", "dimensional_weight_divisor": 5000,
                    "dimensional_weight_length_unit": "cm", "dimensional_weight_weight_unit": "kg"},
  "items": [{"id": "book", "quantity": 4, "weight": "450 g",
             "dimensions": {"length": "210", "width": "140", "height": "30"}}],
  "containers": [{"id": "box", "tare_weight": "120 g",
                  "inner_dimensions": {"length": "400", "width": "300", "height": "250"}}]
}`), &request)
if err != nil {
	log.Fatal(err)
}
result, err = serialization.Pack(request)
if err != nil {
	log.Fatal(err)
}
optimality = result["optimality"].(map[string]interface{})
fmt.Println(result["score"])           // [0 48000000000 1 882400 840000]
fmt.Println(optimality["lower_bound"]) // [0 48000000000 1 882400 117600]
```

The box bills 6 kg of dimensional weight, which no packing can go below, so the billed weight
attains its bound and the gap moves on to the unused volume. A caller that treats only
`feasible` as success must accept `optimal` as well.

## Boxes cut to measure, flat bags and stacking groups

A **made-to-measure** container is an on-demand box machine. Its `InnerDimensions` is the
largest box it cuts; `domain.NewMadeToMeasure` adds the smallest box and the cut step per
axis, the board price per square metre and the board weight per square metre, and the outer
allowance dimensional weight is billed on. Each trial packs into up to four boxes sized from
the items, smallest first, and keeps the first that takes everything, so the box is compact
instead of a row or a plate:

```go
mm := units.TicksPerMM
machine, err := domain.NewMadeToMeasure(
	[3]int64{60 * mm, 60 * mm, 60 * mm}, // the smallest box
	[3]int64{25 * mm, 25 * mm, 25 * mm}, // the cut step
	1000,                                // board, minor units per square metre
	0,                                   // board weight, weight ticks per square metre
	[3]int64{3 * mm, 3 * mm, 3 * mm})    // board thickness on each side
cutter, err := domain.NewContainer(domain.ContainerSpec{ID: "machine", CostMinor: 40,
	InnerDimensions: domain.MustDimensions(1510*mm, 1510*mm, 1510*mm), MadeToMeasure: machine})
```

The packed container is the box that ships: its `InnerDimensions`, `OuterDimensions`,
`CostMinor` and `TareWeight` are the fabricated box's, every objective prices it, and
`AchievedDimensions()` is the extent of its contents before it was rounded onto the machine
grid. A void-fill reserve is kept: when the tight box would leave less empty than
`void_fill_reserve_ratio` asks, the machine cuts the next size up that keeps it, so the box is
larger only when it has to be. A JSON request that gives such a container axles or obstacles,
or fixes a placement in it, is refused as an unsupported feature; a plan revision turns a box
already cut into stock instead (see [plan revisions](#fixed-placements-and-plan-revisions)).

A **flat bag** reads `InnerDimensions` as a poly mailer's flat length, flat width and largest
filled thickness, and admits a packing only when length plus thickness and width plus
thickness of the load fit the bag. Its dimensional weight is billed on the load's
`AchievedDimensions()`, and bags and boxes mix in one plan:

```go
mailer, err := domain.NewContainer(domain.ContainerSpec{ID: "mailer", DeformableBoundary: domain.FlatBag,
	InnerDimensions: domain.MustDimensions(240*mm, 140*mm, 100*mm)})
```

**Stacking groups** say which item may rest directly on which: "pallets may carry pallets
and cartons, never drums". An item with no group may not rest on a constrained one, every
supporter of a bridging item must accept it, and `Stackable = false` still wins:

```go
pallet := domain.NewItemSpec("pallet", palletSize)
group := "pallet"
pallet.StackingGroup, pallet.AcceptsStackingGroups = &group, []string{"pallet", "carton"}
```

In a JSON request these are `container.made_to_measure`, `container.deformable_boundary:
{"kind": "flat_bag"}`, `item.stacking_group` and `item.accepts_stacking_groups`, and the
result's containers carry `achieved_dimensions` and `made_to_measure.{cost_minor,
tare_weight}`.

## Pallet overhang, gusseted bags and currency

A pallet may carry a load that passes its deck. `container.pallet_overhang_limit` (in Go,
`ContainerSpec.PalletOverhangLimit` from `domain.NewOverhangLimit`) is how far the load may
pass each end along the length and each side along the width. Only the deck bears weight: a
box on the floor is supported by its overlap with the deck, held to `minimum_support_ratio`
and the centre-of-gravity rule like any supporter. A load the deck holds is never overhung;
one that needs the room is centred, so it overhangs as little as it can. The packed pallet
reports `achieved_dimensions`, and is billed, and handed up to the next nesting level, at the
larger of its declared footprint and that size. Positions are written in the frame of the
overhang zone, so the deck starts at the limit and no coordinate is negative. A pallet with
an overhang limit cannot also have access directions, axles, obstacles, a void-fill reserve,
a cut-to-measure box or an item with a `stop_index`; those are `unsupported_feature`.

A **gusseted bag**, `deformable_boundary: {"kind": "gusseted_bag", "side_gusset_depth": G}`,
is a flat bag whose sides fold out: its width rule reads `b + c <= W + G` instead of
`b + c <= W`, and everything else is the flat bag's. In Go it is
`DeformableBoundary: domain.GussetedBag` with `SideGussetDepth`.

A gusseted bag may also have a **bottom gusset**, `bottom_gusset_depth: K` (at most twice the
length), alone or with a side gusset; its length rule then reads `2(a + c) <= 2L + K`. With
`orientation: "standing"` the bag is a pouch standing on that gusset: it is packed upright in a
`W x H x L` frame, its rules read `2(b + c) <= 2L + K` and `a + b <= W + G`, and
`inner_dimensions` still reports the declared size. A standing bag needs a bottom gusset. In Go
these are `ContainerSpec.BottomGussetDepth` and `ContainerSpec.BagOrientation`
(`domain.BagFlat`, the default, or `domain.BagStanding`); `Container.Girth` gives both rules.

```go
mm := units.TicksPerMM
bottom := units.MustLength(60 * mm)
pouch, err := domain.NewContainer(domain.ContainerSpec{ID: "pouch", DeformableBoundary: domain.GussetedBag,
	BottomGussetDepth: &bottom, BagOrientation: domain.BagStanding,
	InnerDimensions: domain.MustDimensions(300*mm, 150*mm, 100*mm)})
if err != nil {
	log.Fatal(err)
}
bottle := domain.NewItemSpec("bottle", domain.MustDimensions(50*mm, 50*mm, 150*mm))
bottle.Quantity = 3
bottle.AllowedRotations = []domain.Rotation{domain.LWH}
bottles, err := domain.NewItem(bottle)
if err != nil {
	log.Fatal(err)
}
fast, _ := config.New(config.Default(config.Fast))
result, err := packer.New(fast, nil).Pack([]*domain.Item{bottles}, []*domain.Container{pouch})
if err != nil {
	log.Fatal(err)
}
fmt.Println(len(result.Containers), len(result.Containers[0].Placements())) // 2 2
```

Two upright bottles fit one standing pouch, so the third opens a second.

A request may declare its **currency**, an ISO 4217 code such as `"EUR"`, and so may each
`rate_table`. The result and every alternative echo it as `currency`; it is never scored and
never converted. A rate table priced in another currency than the request, or one that states
a currency the request does not declare, is refused rather than added up. In Go,
`Packer.PackWithCurrency` takes it and `RateTable.WithCurrency` prices a table.

```go
mm := units.TicksPerMM
overhang := domain.NewOverhangLimit(units.MustLength(50*mm), units.MustLength(50*mm))
pallet, err := domain.NewContainer(domain.ContainerSpec{ID: "pallet",
	InnerDimensions: domain.MustDimensions(1200*mm, 800*mm, 1500*mm), PalletOverhangLimit: &overhang})
if err != nil {
	log.Fatal(err)
}
// panel: two upright 1260 x 400 x 300 mm panels, 60 mm longer than the deck.
currency := "EUR"
result, err := packer.New(cfg, nil).PackWithCurrency([]*domain.Item{panel}, []*domain.Container{pallet}, nil, &currency)
if err != nil {
	log.Fatal(err)
}
packed := result.Containers[0]
fmt.Println(*result.Currency, packed.AchievedDimensions().Length().Ticks()/mm) // EUR 1260
for _, placement := range packed.Placements() {
	fmt.Println(placement.PlacementID(packed.ID())) // ["pallet#1",320000,800000,0,"panel","LWH"] ...
}
```

The panels overhang 30 mm at each end, so the pallet is billed 1260 mm long.
[`examples/constraints`](examples/constraints) loads a pallet that needs its overhang and
one that does not; [`examples/shapes`](examples/shapes) fills a flat and a gusseted pouch.

## The money ceiling, the measure grammar and the hull cap

Every Packvium engine reads the same numbers the same way.

- **One money ceiling, 2^53 - 1 minor units.** A `rate_table` whose top bracket, with its
  minimum charge and fuel surcharge, prices above it is `above_maximum` at
  `/containers/<n>/rate_table`, on the JSON path and on the object path alike. A commerce quote
  refuses the first amount above it, in the order the quote reports them, with
  `quote amount <n> is above 9007199254740991 and cannot be represented exactly`. A plan
  revision refuses a made-to-measure stock box whose price would pass it.
- **The ceiling holds for sums too.** A packing score adds up the containers it opens, so the
  most the items could open is held to the ceiling before any packing starts: an opened
  container holds at least one item, so at most as many open as there are items, the dearest
  types first, each up to its `quantity` (all of them when it has none). Their cost
  (`cost_minor`, or the price of the largest box a `made_to_measure` machine cuts) is summed
  first, then their landed charge (the top bracket or the minimum charge, plus the fuel
  surcharge). Past the ceiling the request is `above_maximum` at `/containers`, `must cost at
  most 9007199254740991 minor units in all across the containers the items can open` or `must
  bill at most ...`, on the JSON path and on the object path alike. A container type with a
  `quantity` keeps the sum to what it can open.
- **Commerce integers are exact.** Every integer in a commerce document or request lies within
  +/-(2^53 - 1); anything outside is refused at its path with `expected an exact integer`
  before any quote arithmetic, and a tariff's zone map checks every zone's type, in code-point
  order of the zone, before any sign. A whole number written as a float (`2.0`) is that
  integer; a fraction or a boolean is refused. Every number in a policy predicate's `value`
  and in `request.context`, nested ones included, is held to the same rule, an object's keys
  walked in code-point order, so `2.0` in a rule equals `2` in the context.
- **One measure grammar.** A measure is an integer, a decimal (`12.5`), a fraction (`3/4`) or a
  mixed number (`1 1/2`) in ASCII digits, optionally followed by a unit, or the
  `{"value": ..., "unit": ...}` object. Exponents (`1e2`), digit separators (`1_00`),
  non-ASCII digits, a bare leading or trailing point (`.5`, `5.`), hexadecimal and spelt-out
  units (`100 millimeters`) are refused. A decimal may carry at most 18 fractional digits.
  Only the six ASCII spaces (space, tab, line feed, carriage return, form feed, vertical tab)
  pad a value, the text before a unit suffix or a unit code; a no-break space (U+00A0) may
  only separate a mixed number's parts (`"12\u00a01/2"`), and other Unicode spaces are no
  padding at all. A length takes the suffixes `mm`, `cm`, `m`, `in`, `inch`, `inches`, `ft`
  and `tick(s)`, a weight `mg`, `g`, `kg`, `oz`, `lb(s)` and `tick(s)`, in either ASCII case:
  `"100 kg"` is no length. A fraction is read exactly however long its numerator and
  denominator, and `{"value": 1.5}` is refused as a bare `1.5` is.
- **At most 32 hull vertices.** A longer `hull_vertices` list is `above_maximum`.
- **Integral floats are integers.** `effort_budget` limits and `tag_limits` written as `1000.0`
  are read as the integer they equal.

```go
_, err = serialization.Pack(map[string]interface{}{
	"items": []interface{}{map[string]interface{}{"id": "a", "quantity": int64(1),
		"dimensions": map[string]interface{}{"length": "1e2", "width": "10", "height": "10"}}},
	"containers": []interface{}{map[string]interface{}{"id": "box",
		"inner_dimensions": map[string]interface{}{"length": "400", "width": "300", "height": "250"}}},
})
fmt.Println(err) // invalid_request: /items/0/dimensions/length: must be a measure
```

Two of the same boxes for two items, each priced at 2^52 minor units, would sum past the
ceiling; a no-break space pads nothing:

```go
_, err = serialization.Pack(map[string]interface{}{
	"items": []interface{}{map[string]interface{}{"id": "a", "quantity": int64(2),
		"dimensions": map[string]interface{}{"length": "100", "width": "100", "height": "100"}}},
	"containers": []interface{}{map[string]interface{}{"id": "box", "cost_minor": int64(1) << 52,
		"inner_dimensions": map[string]interface{}{"length": "100", "width": "100", "height": "100"}}},
})
fmt.Println(err) // invalid_request: /containers: must cost at most 9007199254740991 minor units in all across the containers the items can open

_, err = serialization.Pack(map[string]interface{}{
	"items": []interface{}{map[string]interface{}{"id": "a", "quantity": int64(1),
		"dimensions": map[string]interface{}{"length": "\u00a0100", "width": "12\u00a01/2", "height": "10"}}},
	"containers": []interface{}{map[string]interface{}{"id": "box",
		"inner_dimensions": map[string]interface{}{"length": "400", "width": "300", "height": "250"}}},
})
fmt.Println(err) // invalid_request: /items/0/dimensions/length: must be a measure
```

Every engine also lists `unpacked_items` in one order, in the answer and in every alternative:
the items in the order the request lists them, each item's instances by number (`crate#2`
before `crate#10`). Which instances a search leaves out is its own; the order it reports them
in is not.

```go
err = json.Unmarshal([]byte(`{
  "configuration": {"solver_profile": "fast"},
  "items": [{"id": "drum", "dimensions": {"length": "500", "width": "500", "height": "500"}},
            {"id": "crate", "quantity": 11, "dimensions": {"length": "100", "width": "100", "height": "100"}}],
  "containers": [{"id": "box", "quantity": 1,
                  "inner_dimensions": {"length": "100", "width": "100", "height": "100"}}]
}`), &request)
if err != nil {
	log.Fatal(err)
}
result, err = serialization.Pack(request)
if err != nil {
	log.Fatal(err)
}
for _, entry := range result["unpacked_items"].([]interface{}) {
	fmt.Print(entry.(map[string]interface{})["item_id"], " ")
}
fmt.Println() // drum#1 crate#2 crate#3 crate#4 crate#5 crate#6 crate#7 crate#8 crate#9 crate#10 crate#11
```

## Placement ids and rotations

Every placement in a result carries `placement_id`, the canonical JSON of `[container id, x,
y, z, item type, orientation]` with the position in ticks: unique within a result, and the
same in every engine. `Placement.PlacementID(containerID)` and `domain.PlacementID` compute
it. A fixed placement, a revision event and an execution-plan step may quote it; a quoted id
must name exactly the box its other fields describe, or the request is refused with
`invalid_fixed_placement` at the id's pointer. Packed containers are numbered per type,
`pallet#1`, `pallet#2`, `box#1`, so an id does not depend on the order of other types.

A `convex_hull` item may list any of the 24 proper rotations of a cube in
`allowed_rotations`: the six legacy codes keep their names and stay the default, and 18
signed codes spell each axis's sign, so `-L-W+H` is the half turn about the vertical that
lets two copies of one wedge meet along its diagonal. `domain.EveryRotation()` lists all 24 in
table order, the order every tie between rotations is broken by. A signed code on anything
but a hull is refused, and so is an item whose rotation list is empty once `keep_upright` has
kept only the upright codes.

## Nested packing

Package `nested` packs level by level: what one level packs becomes the items of the next,
so units go into cartons and cartons onto pallets in one call. `nested.Pack` keeps the best
carton set at each level and hands it up. `nested.PackWithBeam(items, levels, k)` carries the
k best instead and keeps the chain whose outermost level scores best, so a dearer carton set
can win when the pallet built from it wastes less space; a width of 1 is `nested.Pack`,
answer for answer, and a width below 1 is `nested.ErrBeamWidth`. It costs at most
L * k * (T + 1) level packs for L levels offering at most T containers each.

```go
chain, err := nested.PackWithBeam(items, levels, 3)
if err != nil {
	log.Fatal(err)
}
cartons, pallet := chain.Levels[0], chain.Levels[1]
fmt.Println(len(cartons.Containers), pallet.Score)
```

[`examples/nested`](examples/nested) compares widths 1 and 3 on the same order.

## Solver profiles

`solver_profile` in JSON, or the `Profile` of a `config.Options`, picks how hard the search
tries:

| Profile | What it runs |
| --- | --- |
| `fast` | One ordering and one solver, plus one homogeneous-block start when the order has more than one item type. |
| `balanced` (default) | The extreme-point and layer searches over several item orderings, plus a homogeneous-block start. |
| `quality` | More orderings, more searches (homogeneous blocks, extreme points, maximal spaces, layers), a beam over container plans, and exact search for small orders. Slower. |
| `exact_small` | Bounded exact search when the order has at most `exact_item_limit` items (7, counting quantity). Above that, the `balanced` searches without its block start. |

Over JSON every profile defaults to `time_limit_ms` 1000, eight orderings (one under `fast`)
and `alternatives: 3`, the winner included. JSON `quality` also raises the candidates per item
and the beam width to 16, and the container-plan node limit to 100,000.

Go has no constructor per profile, where Python has `PackingConfig.fast()` and the rest:
`config.Default(profile)` returns the `Options` Python's constructor would build, and
`config.New` validates them. `config.Default(config.Fast)`, `config.Balanced`, `config.Quality`
and `config.ExactSmall` set `TimeLimitMS` to 200, 1000, 5000 and 10000. `config.Fast` keeps 1
ranked answer (`TopK`), and `config.Quality` runs 24 orderings and keeps 5, with the JSON
`quality` breadth. So `"solver_profile": "quality"` in JSON searches less than
`config.Default(config.Quality)` unless you set `multi_start_orders`, `alternatives` and
`time_limit_ms` to match.

An `effort_budget` (`Options.EffortBudget`, a `*config.EffortBudget`, in Go) makes any profile
reproducible; see [Determinism](#determinism). The cross-engine detail is in
[docs/GUIDE.md](https://github.com/packvium/packvium-python/blob/v1.13.0/docs/GUIDE.md#choosing-a-solver-profile).

## Commerce

Package `commerce` prices a shipment, evaluates an eligibility policy and resolves catalog
versions. Each of the three functions takes one commerce document (your published tariffs,
policy rules and catalog versions) and one request, and returns a result document:

```go
quote, err := commerce.Quote(document, map[string]interface{}{
	"carrier_id": "acme", "service_id": "ground", "tariff_version": 1,
	"zone": "zone-a", "actual_weight_g": 1200, "volume_mm3": 6000000,
	"requested_accessorials": []interface{}{"liftgate"},
})
```

`commerce.EvaluatePolicy` and `commerce.CatalogVersionInfo` work the same way. A request
the commercial model is entitled to refuse is not an error: it is a result whose `status`
is `rejected` with a code from `commerce.RejectionCodes`. Every "which version applies"
question is answered from a pin or an instant you supply, never from the clock.
[`examples/commerce`](examples/commerce) walks through all three.

## Execution plans

A packing result says where every box goes; an operator needs a work order. Package
`execution` derives one from a validated result: what the solver decided under `facts`, the
sentence a screen shows under `presentation` together with the fields it `cites`,
placements referenced by item type, orientation and exact position, and every unplaced item
with its proof level carried through unsoftened.

```go
result, err := serialization.Pack(request)
plan, err := execution.BuildPlan(request, result, nil)
fmt.Println(plan["format"]) // packvium-execution-plan/v1

// A loading order is injected, never guessed: container 0's placements, in lifting order.
ordered, err := execution.BuildPlan(request, result, map[int][]int{0: order})

canonical, err := execution.CanonicalPlanJSON(plan)
```

Without a loading order the plan says `"order": "unavailable"` rather than presenting the
solver's search order as a safe one; with one, which must be a permutation of the
container's placements, each step is numbered. The package imports no solver, no validator
and no clock, and `CanonicalPlanJSON` is byte-identical to the other engines' plan of the
same result. Since 1.3.0 that form is RFC 8785, the canonical JSON the operational artifact
uses. [`examples/execution`](examples/execution) prints a whole plan.

## Operator locks

An operator standing at the truck can pin a box: "this printer stays here". Package
`execution/locks` turns that into a second plan, never an edited one. A lock is read from the
plan's own placement reference and becomes an ordinary placement constraint, so the re-solve
runs the same solvers under the same independent validation; a lock can forbid alternatives
to itself and nothing else.

```go
pinned, err := locks.LocksFromPlan(plan, 0, []string{"printer"})
resolved, err := locks.ResolveWithLocks(request, pinned, nil)
if !resolved.Preserved() {
	for _, missed := range resolved.Missing() {
		fmt.Println("not honoured:", missed.ItemType(), missed.PositionTicks())
	}
}
// resolved.Result() is a separate result; the approved one is untouched.
```

A lock the solve cannot honour (unsupported, overloaded, out of reach) is an answer:
`Preserved()` is false and `Missing()` names it, and the result is the engine's ordinary
answer, with any item it could not place listed with its usual reason. A lock set that contradicts itself (two locks claiming the same
space, or an item type the request does not contain) is a `*locks.LockSetError`, returned
before any solve. The third argument keeps your own extensions; the request's `policy` rules
still apply. `locks.NewPlacementLock(containerIndex, itemType, orientation, position)` builds
a lock by hand, and `locks.NewPlacementLockWithID` one that also names its `placement_id`.
Every plan step carries the placement's `placement_id`, `LocksFromPlan` reads it, and a lock
that names one is resolved by it: the container index, a container's position in the
result's emitted order, is not part of the contract.

## Operational artifacts

A warehouse or transport system that receives a plan still cannot draw it, print it or say
where it came from without calling the engine again. Package `artifacts` builds the one
document that can: the plan unchanged, the container and box sizes in ticks, the result's
rendered values for a work order, and provenance -- the request itself, the catalogs, the
deterministic part of `result.algorithm` and whether a replay is guaranteed to be exact.

```go
// order is a loading order from sequence.SafeLoadingOrder, as examples/artifacts computes it.
artifact, err := artifacts.Build(request, result, map[int][]int{0: order})
fmt.Println(artifact["format"]) // packvium-operational-artifact/v1

canonical, err := artifacts.ExportJSON(artifact)     // RFC 8785, the bytes every engine emits
csv, err := artifacts.ExportCSV(artifact)            // RFC 4180, one row per step and unplaced item
html, err := artifacts.ExportWorkOrderHTML(artifact) // a self-contained page to print

if _, err := artifacts.ExportCSV(map[string]interface{}{"format": "v2"}); err != nil {
	fmt.Println(err.(*artifacts.Error).Code) // unknown_format
}
```

A refusal is an `*artifacts.Error` whose `Code` is one of a closed set every engine shares:
`invalid_request`, `invalid_result`, `invalid_plan_input`, `mixed_units`,
`number_out_of_range`, `invalid_string`, `invalid_value`, `unknown_format` and
`invalid_json`. Numbers beyond 2^53 - 1 are refused, because JavaScript would already hold
a different one, and an export refuses such a number with `number_out_of_range` rather than
clamping it. `artifacts.Parse` and `artifacts.FromJSON` read JSON text with integers kept
exact; decode with them rather than with `encoding/json` alone, which turns an escaped lone
surrogate (`"\ud800"`) into U+FFFD where the other engines refuse it. Exports read the
artifact through its canonical bytes, so a `float64` `1.0` prints as the `1` every other
engine reads back. `artifacts.ReplayLevel(result)` answers `exact` or `not_guaranteed`, the
promise an artifact of that result would make, without building one.
[`examples/artifacts`](examples/artifacts) builds and exports one.

## Validating a result

`validation.ValidateResult(request, result)` judges any engine's result against its request,
both as JSON text, and returns the issues the reference validator returns for the same
documents: the same codes, the same details, in the same order. It shares no code with the
solver: units, geometry, support, load and the objective vector are recomputed from the two
documents, so it catches a defect inside the engine as well as a hand-edited result. An empty
list means valid. Documents it cannot judge at all are refused with a
`*validation.MalformedResult` whose `Kind` is `contract` (the result lacks the documented
shape) or `shape` (a value of the wrong type, text that is not JSON).

It also recomputes the request's lower bound with its own copy of the formulas and reports
`optimality_bound_mismatch`, `optimality_gap_mismatch`, `score_below_bound` and
`unproven_optimality_claim`; `status: optimal` is accepted only for a complete result that
attains the bound, and a result without `lower_bound` stays valid. A boolean field holding
anything but `true`, `false` or `null`, a `units` that is not an object or holds a key other
than `length`, and an unknown `units.length` are `contract` refusals naming the field; `null`
reads as the default.

Every placement must carry its `placement_id`, recomputed from the placement, and no two may
share one, so a result produced before 1.10 now has `placement_id_mismatch`: re-pack it, or
judge it with the validator of its own release. The validator also checks the result's
`currency` against the request's (`currency_mismatch`), signed rotations on hulls, a pallet's
deck support and achieved size, a made-to-measure box cut larger to keep its reserve, and a
gusseted bag's girth.

Support and load are checked as every engine applies them. Under a `minimum_support_ratio`
above 0, an item resting on at most half its base must keep its base centroid inside the
convex hull of its contact areas, or the result has `centre_of_gravity_unsupported`.
`max_top_load` is held against the whole stack an item bears, an item on several bearers
sharing its weight among them by contact area, so a deck on piers that every engine returns
is valid and `top_load_exceeded` names the overloaded bearer. A compressible item under a
clearance bears its load on its own footprint and height, not its envelope's, and nested
items under a clearance overlap by the nesting height less twice the clearance, over their
own footprint.

```go
request := []byte(`{"items": [{"id": "cube", "dimensions": {"length": "100", "width": "100", "height": "100"}}],
  "containers": [{"id": "box", "inner_dimensions": {"length": "200", "width": "200", "height": "200"}}]}`)
var decoded interface{}
if err := json.Unmarshal(request, &decoded); err != nil {
	log.Fatal(err)
}
packed, err := serialization.Pack(decoded)
if err != nil {
	log.Fatal(err)
}
result, err := json.Marshal(packed)
if err != nil {
	log.Fatal(err)
}
issues, err := validation.ValidateResult(request, result)
fmt.Println(len(issues), err) // 0 <nil>
```

## Fixed placements and plan revisions

A request's `fixed_placements` pins items that are already loaded, or locked in place,
before the solve: item type, container type and instance, the physical origin a result
reports, and an orientation. Fixed items take the first instances of their type, their
containers open first and are always kept, and the solve packs around them with their weight,
support and top load counted. They come back marked `"fixed": true`, and the independent
validator refuses an answer that drops, moves or invents one. A fixed set that is not a valid
packing on its own is refused before any search with a `*domain.InvalidRequestError` whose
`Code` is `invalid_fixed_placement`, reason `malformed` for an entry that is not the schema's
shape (nothing is coerced), `invalid_value` or `cannot_hold`; see [Errors](#errors). With
domain objects the same is
`packer.New(cfg, nil).PackWithFixedPlacements(items, containers, fixed)`.

Package `revisions` records what changed against an approved plan as
`packvium-plan-revision/v1`, an append-only chain: each revision names its parent and the
artifact it replaced by SHA-256 over RFC 8785 bytes, records the events observed against
that artifact (`item_missing`, `container_substituted`, `placement_locked`,
`placement_verified`) and carries the request they produce. The replan is an ordinary solve of
that request; locks and verified placements become fixed placements. A box cut to measure
for the approved plan already exists, so a placement locked in one does not ask for a new
cut: the derived request turns it into a stock container `<type>@<revision>#<instance>` at
the size, price and tare the approved artifact records, takes it from the machine's quantity
and fixes the item inside it (`revisions.StockCutBoxes`). Checking such a revision needs its
artifact, so `VerifyRevisionChain` without it reports `artifact_required`.

```go
root, err := revisions.RootRevision(request)
next, err := revisions.DeriveRevision(root, approvedArtifact, events)
issues, err := revisions.VerifyRevisionChain([]interface{}{root, next}, []interface{}{nil, approvedArtifact})
digest, err := revisions.DocumentDigest(next) // "sha256:..."
```

A refusal is a `*revisions.Error` with a code every engine shares (`invalid_revision`,
`invalid_event`, `event_conflict`, `invalid_artifact`, or a canonical-form code). The
package calls no solver, validator or clock. `intelligence/revisionoutcomes` turns a
revision's events into outcome-ledger events, so what happened on the dock becomes evidence
for the historical evaluation. [`examples/revisions`](examples/revisions) replans a
half-loaded job.

## Weight rebalancing

The packer opens as few containers as it can and fills the first one tightly. When the
containers should weigh about the same -- two pallets on a forklift -- run
`packer.RebalanceWeight` on the finished packing. It moves one item at a time from the
heaviest container to a lighter one, and keeps a move only when the item has a real place in
its new container and the whole packing still passes the independent validator: it never
adds a container, drops an item or leaves one resting on a gap, and fixed placements stay
where they are. It stops when no single move narrows the gap, after `MaxMoves` (64 by
default) or at `TimeLimitMS`; it is greedy, so the split is better, not necessarily the most
even one possible.

```go
result, err := packer.New(cfg, nil).Pack(items, pallets)
request, err := domain.NewPackingRequest(items, pallets)
rebalanced, err := packer.RebalanceWeight(request, result.Containers, result.Unpacked, cfg,
	packer.DefaultRebalanceOptions())
for _, move := range rebalanced.Moves {
	fmt.Println(move.ItemID, move.FromContainerID, "->", move.ToContainerID) // paint-20l#6 pallet#1 -> pallet#2
}
```

Under a landed-cost objective it refuses what `Pack` refuses, and never makes a move that
prices a container past its rate table. [`examples/rebalancing`](examples/rebalancing) evens
out two pallets.

## Scenarios, recommendations and holdout replay

The packages under `intelligence/` answer the question that comes after packing well: is a
new carton set, tariff or rule actually an improvement? None of them returns a single
blended score, reads the clock or packs anything itself; your code supplies the evaluation
as a function.

```go
baselinePin, _ := simulation.NewScenarioVersionPin(simulation.VersionPinSpec{CatalogVersion: simulation.Version(1)})
treatmentPin, _ := simulation.NewScenarioVersionPin(simulation.VersionPinSpec{CatalogVersion: simulation.Version(2)})

// evaluate(orderID, pin) packs one order under one pin and returns its metrics.
baseline, err := simulation.RunScenario("current-cartons", baselinePin, orderIDs, evaluate)
treatment, err := simulation.RunScenario("proposed-cartons", treatmentPin, orderIDs, evaluate)

higherIsBetter := map[string]bool{"cost_minor": false, "utilisation": true}
reports, err := simulation.CompareScenarios(baseline, treatment, higherIsBetter)
for _, report := range reports {
	fmt.Println(report.Profile(), report.Winner(), report.ParetoOptimal())
}
```

- **`intelligence/pareto`** decides dominance: no worse on every axis and strictly better on
  one. A genuine trade-off has no winner, and the report says so.
- **`intelligence/simulation`** runs an order corpus under a version pin and compares two
  scenarios order by order; two different corpora are refused.
- **`intelligence/recommendations`** proposes a change from the orders both arms packed
  (`recommendations.Propose`), returns nil when the evidence is below the bar you set, and
  publishes only through an explicit approval: `Approve`, `ApproveCatalog` or
  `ApprovePolicy`, the last two through the commerce registries.
- **`intelligence/outcomes`** is an append-only ledger of what happened to each shipment,
  with a closed field list per event type and corrections that supersede rather than
  overwrite.
- **`intelligence/holdout`** replays a recommendation against decisions recorded after a
  split instant you choose. Your independent validator judges every packing before any
  metric is compared, a rejected packing never counts as an improvement, and a
  recommendation that cites a held-out decision is refused.

```go
evaluation, err := holdout.EvaluateOnHistory(*recommendation, ledger, holdout.Replay{
	DecisionIDs: decisionIDs, BaselinePin: baselinePin, TreatmentPin: treatmentPin,
	Evaluator: replay, Validator: validate, HigherIsBetter: higherIsBetter,
}, 500)
fmt.Println(evaluation.Improved(), evaluation.Regressed(), evaluation.TradedOff(), evaluation.Unpackable())
```

[`examples/intelligence`](examples/intelligence) runs the whole story on five orders and
four historical shipments.

## Examples

[`examples/`](examples) has one runnable program per directory. `go test ./examples/` is the
test suite's run of every example: it checks each one's output against a recorded copy; the
output uses the notation shared by every Packvium language.

| Example | What it shows | Run it |
| --- | --- | --- |
| [`basic`](examples/basic) | The smallest useful call: items go in and placements come out. | `go run ./examples/basic` |
| [`checkout`](examples/checkout) | A shop's checkout: map product rows and a cart onto a request, and read the parcels back. | `go run ./examples/checkout` |
| [`fulfilment`](examples/fulfilment) | A warehouse job: choose the carrier service a policy allows, pack, check the plan with the validator, and price every parcel. | `go run ./examples/fulfilment` |
| [`objectives`](examples/objectives) | All seven objectives, each on a load where it chooses differently, `maximum_volume` against the default included. | `go run ./examples/objectives` |
| [`constraints`](examples/constraints) | Upright-only, floor-only, top-load limits and tags, what an item may rest on and how much a floor may bear, and how to read why an item was refused. | `go run ./examples/constraints` |
| [`policy`](examples/policy) | Packing rules with an id, a version and a site: keep chemicals from food everywhere, and lithium in a rated box only where one warehouse says so. | `go run ./examples/policy` |
| [`stacking_groups`](examples/stacking_groups) | Which goods may rest directly on which: glass that carries only glass or cartons, never drums. | `go run ./examples/stacking_groups` |
| [`units`](examples/units) | Why there are no floats: fractional inches, exact ticks, and a refusal caused by a single tick. | `go run ./examples/units` |
| [`serialization`](examples/serialization) | The JSON contract, and which mistakes are refused and which are ignored. | `go run ./examples/serialization` |
| [`shapes`](examples/shapes) | Items that do not fill their box: wedges sharing a crate as `convex_hull`, two copies of one wedge under a signed rotation, a cushion that compresses until the crush limit refuses it, a flat and a gusseted pouch, and a pouch standing on its bottom gusset. | `go run ./examples/shapes` |
| [`nested`](examples/nested) | Units go into cartons and cartons go onto a pallet, in one call, greedily and with a beam across levels. | `go run ./examples/nested` |
| [`extensions`](examples/extensions) | Custom placement rules, item orders and candidate scorers plugged into the solver. | `go run ./examples/extensions` |
| [`commerce`](examples/commerce) | Rate a shipment, apply an eligibility rule and pin a catalog version. | `go run ./examples/commerce` |
| [`artifacts`](examples/artifacts) | Hand a result to a warehouse system: one document with geometry and provenance, a CSV, a printable work order. | `go run ./examples/artifacts` |
| [`execution`](examples/execution) | Turn a result into a work order, then pin a box with an operator lock and see both ways a lock can fail. | `go run ./examples/execution` |
| [`revisions`](examples/revisions) | Replan a half-loaded job: keep a loaded box where it is, record a missing item against the approved plan, and audit the chain. | `go run ./examples/revisions` |
| [`intelligence`](examples/intelligence) | Compare two carton sets order by order, propose the change, and replay it against history it has not seen. | `go run ./examples/intelligence` |
| [`errors`](examples/errors) | Turn a refused request into a useful answer, the way a web handler would: one reason, one pointer, one message. | `go run ./examples/errors` |
| [`fixed_placements`](examples/fixed_placements) | Pack a trailer that is already partly loaded, and what happens when the record of what is on board is impossible. | `go run ./examples/fixed_placements` |
| [`limits`](examples/limits) | Obstacles, item caps, tag limits, eligible containers and a fleet cap on a courier's van and bikes. | `go run ./examples/limits` |
| [`rebalancing`](examples/rebalancing) | Even out the weight across pallets after packing. | `go run ./examples/rebalancing` |
| [`reproducibility`](examples/reproducibility) | The same answer on every machine: an effort budget against a wall-clock limit. | `go run ./examples/reproducibility` |
| [`trucking`](examples/trucking) | A delivery van with axle ratings, rear doors and a three-stop route, and the loading order a driver follows. | `go run ./examples/trucking` |

Run them from the module root.

## Command line

`cmd/packvium` reads a JSON packing request (a file argument, or standard input) and writes
the result JSON to standard output, or to `-o FILE`. The formats are the ones every other
Packvium engine uses.

```bash
go build -o packvium ./cmd/packvium
echo '{"items":[{"id":"box","quantity":8,"dimensions":{"length":"50","width":"50","height":"50"}}],"containers":[{"id":"carton","inner_dimensions":{"length":"100","width":"100","height":"100"}}]}' | ./packvium
```

A refused request exits with status 1 and prints the reason on standard error, in the same
wording as the other engines; a usage error exits with status 2. `cmd/packvium-commerce`
is the same for the commerce API.

## Determinism

The same input always gives the same result.

- **Exact arithmetic.** Length is counted in ticks of 1/16000 mm and weight in ticks of
  1/8 µg. Coordinates are never floating-point numbers, so rounding cannot change where an
  item is placed. Volumes are exact arbitrary-precision integers.
- **No hidden inputs.** The only random source is a seeded generator (`seed` in the
  configuration) that every engine implements identically, and no output depends on map
  iteration order. The only effect of the clock is the time limit you set: a generous
  `time_limit_ms` is a safety fuse, and an `effort_budget` gives bit-identical truncation
  where a limit is reached. Under an `effort_budget` every start runs until the budget
  refuses work it still had, and the clock stops the search only as a whole, setting
  `time_limit_reached`. `effort_limit_reached` and a start's `truncated` mean the budget
  refused pending work; a start that finishes on exactly its budget is complete. Read
  `termination.any_start_truncated` when an answer must not depend on the budget.
- **Checked answers.** An independent validator checks every solution again before it is
  returned.
- **No clock above the packer.** Execution plans, commerce answers, locks, scenarios,
  recommendations and holdout replays are functions of what you pass in; every "as of" is an
  instant you supply.

## Differences from the Python engine

Valid requests get identical results. This module differs from the Python package in a few
places, none of which shows up in the conformance corpus:

- Lengths and weights are 64-bit ticks, as in PHP and Java. Every engine refuses a request
  past the admission ceilings, so this shows only where a value is built in code or derived:
  a `units.Length` or `units.Weight` constructor refuses a value past 2^63 - 1 ticks before
  the packer could name the ceiling, and a dimensional weight past 2^63 - 1 ticks is refused
  where Python bills it.
- There is no parallel portfolio: starts always run one after another, and a request cannot ask for parallelism in any engine.
- JSON `NaN`/`Infinity` literals, which Python's parser accepts, are refused.
- Errors are returned values where Python raises exceptions, and a Go type makes
  some malformed values impossible to pass at all, such as a lock position without three
  integer axes or a boolean metric.

## Versions and milestones

The module's versions follow the Packvium releases: 1.14.0 here answers every request the way
Packvium 1.14.0 does in the other languages. Within 1.x, field names, status codes and the
objective vector do not change. What each release added is in [CHANGELOG.md](CHANGELOG.md).

## Testing

```bash
go vet ./...
go test ./...   # unit tests, and every example against its recorded output
```

Before each release the module is also run against the full conformance corpus, the shared
requests and expected results every Packvium engine is checked against. API documentation is on
[pkg.go.dev](https://pkg.go.dev/github.com/packvium/packvium-go). To contribute or report a
problem, see [CONTRIBUTING.md](CONTRIBUTING.md); for security reports, [SECURITY.md](SECURITY.md).

## License

MIT.
