# Changelog

What changed in the Go module `github.com/packvium/packvium-go`, release by release. The
format follows [Keep a Changelog](https://keepachangelog.com/1.1.0/) and this project adheres
to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.15.0]

Answers every request the way Packvium 1.15.0 does in the other languages. No API change.

- **Fixed:** an order whose `effort_budget` ran out is finished by one bounded step instead of left with units
  behind.
- **Fixed:** a fraction with more than 64 digits on a side is read as its value.
- **Fixed:** commerce reads a `null` `tariffs`, `policy_rules` or `catalogs` as an absent section.
- **Fixed:** five examples used an internal package. All of them now build in any module.
- **Changed:** an execution plan reads `12.0` as 12.
- **Changed:** the board of a made-to-measure box counts in the weight ceiling of 2^63 − 1 ticks. A
  request past it is refused by name.

## [1.14.1]

Answers every request the way Packvium 1.14.1 does in the other languages. No API change.

- **Fixed:** loads of one item type use fewer or cheaper boxes where a regular lattice leaves
  room.
- **Fixed:** an item turned no taller than its `nesting_height` no longer crashes the solver.
- **Fixed:** a `lowest_cost` plan cut by a limit is reported as cut.
- **Fixed:** the command line no longer calls two ids holding lone surrogates duplicates.
- **The result validator also reports** `gross_weight_mismatch` and `duplicate_container_id`, and
  axles that are not one front and one rear axle inside the container are refused.

## [1.14.0]

Answers every request the way Packvium 1.14.0 does in the other languages, checked against the
1.14.0 conformance corpus.

Check these before upgrading:

- **Refused before any solve:** a seed outside plus or minus 2^53 − 1, more than 1,000,000
  units in all, and a billing objective whose boxes could bill past 2^63 − 1 ticks. The
  upgrade guide says what to send instead.
- **`lowest_cost` keeps the cheaper of two greedy plans,** so two cheap boxes can replace one
  dear one.
- **The result validator reports `policy_rule_broken`** for a result that breaks the request's
  policy.
- **Fixed:** a stock past a 64-bit total is capped instead of packing nothing.

## [1.13.0]

Answers every request the way Packvium 1.13.0 does in the other languages, and from this
release on ships with them at the same version. Checked byte for byte against the 1.13.0
conformance corpus: 493 packing requests, 20 refusal cases, 88 commerce cases, the execution
plan of every expected result, 518 operational-artifact cases, 153 plan-revision cases, 420
malformed requests and 79 valid edge cases. Every 1.12.0 expected result keeps its placements,
score and bound.

Check these before upgrading:

- **Commerce refuses fractional numbers.** A number with a fractional part in a policy
  predicate `value` or anywhere in `request.context`, lists and nested objects included, is
  refused with `expected an exact integer` at its path, such as `request.context['max_c']`. The
  keys of an object are checked in code-point order, so the first refusal is the same in every
  engine. A whole number written as a float reads as that integer everywhere in a commerce
  document or request: `2.0` in a predicate now equals `2` in the context, where 1.12.0 never
  matched them.
- **An execution plan refuses a value that is not an exact integer.** A coordinate in ticks or
  a score entry (the winner's or an alternative's) that is a fraction, a string, a boolean or
  null is an error, `<what> must be an exact integer, got '<value>'`. 1.12.0 truncated `12.7`
  to 12, parsed `"12.5"` and read `true` as 1. Only a malformed result reaches this path.
- **Building an execution plan from a malformed result names what is wrong:** a missing `position`, axis, `ticks`, `item_type` or `orientation` by its path (such
  as `'position.y'`), and a `score` that is not a list as `score must be a list of exact
  integers`. The port used to read `0`, `""`, `false` and `{}` as an
  empty score.
- **`recommendations.Approve`, `ApproveCatalog` and `ApprovePolicy` refuse a negative time
  before they publish.** They used to append to the registry, or call the publisher, and then
  return `approved_at cannot be negative`.

Also new: the `policy` and `stacking_groups` examples, and new sections in `constraints`
(`ground_contact_rule`, `max_stack_density`), `objectives` (`maximum_volume`) and `shapes` (a
pouch standing on its bottom gusset).

## [1.12.0]

Answers every request the way Packvium 1.12.0 does in the other languages, checked byte for
byte against the 1.12.0 conformance corpus: 489 packing requests, 20 refusal cases, 83
commerce cases, the execution plan of every expected result, 514 operational-artifact cases,
153 plan-revision cases, 420 malformed requests and 79 valid edge cases, the 3
unsupported-placement and 13 unpacked-reason requests every engine must answer alike, the 8
nested-beam cases and every case of the full result-validation suite. Every 1.11.0 expected
result keeps its placements, score and bound; where items are left out, they are now listed in
one order.

Check these before upgrading:

- **The money ceiling holds for sums.** After the total weight, a request is refused when the
  containers its items could open would cost, or bill, more than 2^53 - 1 minor units in all:
  at most as many open as there are items, the dearest types first, each up to its
  `quantity`. Cost (`cost_minor`, or the price of a `made_to_measure` machine's largest box)
  is checked first, then the landed charge (the top bracket or minimum charge plus the fuel
  surcharge). The refusal is `above_maximum` at `/containers`, `must cost at most
  9007199254740991 minor units in all across the containers the items can open` or `must bill
  at most ...`, and `Packer.Pack` refuses objects the same way. A request whose container
  types have no `quantity` and a large cost or rate table can now be refused where 1.11.0
  packed it; giving the types a `quantity` keeps the sum to what they can open.
- **Commerce integers are held to +/-(2^53 - 1).** An integer outside that range anywhere in a
  commerce document or request is an input error, `expected an exact integer`, at its path,
  before any quote arithmetic. A tariff's zone map checks every zone's type, in code-point
  order of the zone, before any sign.
- **Measures padded with anything but the six ASCII spaces are refused.** Only space, tab,
  line feed, carriage return, form feed and vertical tab pad a value, the text before a unit
  suffix or a unit code (`units.length`, a measure object's `unit`). A no-break space (U+00A0)
  may separate a mixed number's parts (`"12\u00a01/2"`) but pads nothing, so `"\u00a0100"`
  and `"100\u00a0mm"` are `wrong_type`; U+2003, U+0085 and U+001C to U+001F are not
  padding either. `units.ParseLength`, `units.ParseWeight` and the unit tables read the same way.
- **A unit suffix belongs to its kind, in ASCII case only.** A length takes `mm`, `cm`, `m`,
  `in`, `inch`, `inches`, `ft` and `tick(s)`; a weight `mg`, `g`, `kg`, `oz`, `lb(s)` and
  `tick(s)`. `"100 kg"` is no length and `"100 mm"` no weight, and a suffix spelt with the
  Kelvin sign or the long s is not a unit.
- **`{"value": 1.5}` is refused as a bare `1.5` is.** A measure object's value may be a whole
  number written as a float, but not a fraction in binary floating point; 1.11.0 read it as
  its decimal spelling.
- **`unpacked_items` is listed in request order**, each item's instances by number
  (`crate#2` before `crate#10`), in the answer and in every alternative. Which instances are
  left out is unchanged; only the order they are listed in is new.

### Changed

- **The safe removal and route removal orders** (`sequence.SafeRemovalOrder`,
  `SafeRouteRemovalOrder`, `SafeLoadingOrder`) and the validator's unloading check find the same
  orders and verdicts in O(n^2 * d) instead of O(n^3 * d) for n placements and d directions.

## [1.11.0]

Answers every request the way Packvium 1.11.0 does in the other languages, checked byte for
byte against the 1.11.0 conformance corpus: 488 packing requests, 20 refusal cases, 81
commerce cases, the execution plan of every expected result, 513 operational-artifact cases,
152 plan-revision cases, 410 malformed requests and 77 valid edge cases, the 3
unsupported-placement and 12 unpacked-reason requests every engine must answer alike, the 8
nested-beam cases and every case of the full result-validation suite. Every 1.10.0 expected
result keeps its placements and score; the fifteen that use `shipping_cost` or
`lowest_landed_cost` now report the bound that proves them, and two of those are `optimal`.

Check these before upgrading:

- **Newly refused measure spellings.** One grammar reads every measure: an exponent (`1e2`), a
  digit separator (`1_00`), non-ASCII digits, a bare leading or trailing point (`.5`, `5.`),
  hexadecimal (`0x64`) and a spelt-out unit (`100 millimeters`) are refused, and so is a
  decimal with more than 18 fractional digits. `units.ParseLength` and the other parsers
  follow the same grammar.
- **One money ceiling, 2^53 - 1 minor units.** A `rate_table` whose top bracket, minimum charge
  and fuel surcharge included, prices above it is `above_maximum` at
  `/containers/<n>/rate_table`, and `Packer.Pack` refuses such a `domain.RateTable` the same
  way. `commerce.Quote` returns an input error for the first amount above it, in report order.
  A plan revision refuses a made-to-measure stock box priced above it.
- **At most 32 hull vertices.** A longer `hull_vertices` list is `above_maximum`, on the JSON
  path and from `domain.NewItem`.
- **Equally ranked containers open in code-point order of their ids**, as in every engine, and
  tariff zones are validated in that order, so the first error a document reports no longer
  depends on map iteration.
- **Integral floats are integers.** `effort_budget` limits and `tag_limits` written as `1000.0`
  are read as `1000`.
- **The reason an item is reported unpacked reads no clock.** Whether support was the blocker
  is decided from the request and the final layout alone, once per item type.
- **A malformed hull vertex is refused in the reference's words**, and a list or object inside
  a refused measure is quoted the way the reference quotes it.

### Added

- **Bottom gussets and standing pouches.** `domain.ContainerSpec.BottomGussetDepth` and
  `BagOrientation` (`domain.BagFlat`, `domain.BagStanding`, `domain.BagOrientations`);
  `Container.BottomGussetDepth`, `BottomGussetTicks`, `BagOrientation`, `IsUprightFrame` and
  `Girth`; `domain.Girth` with `Admits`, `domain.GirthFor` and `domain.FitsGirthAlone`. A
  bottom gusset K admits `2(a + c) <= 2L + K`; a standing bag packs upright in a `W x H x L`
  frame and reports its declared size.
- **Certified bounds for `shipping_cost` and `lowest_landed_cost`.**
  `algorithm.ObjectiveBoundForConfig` computes every objective's bound from a configuration,
  the two weight-priced ones included, with `algorithm.Billing` and `algorithm.BilledBracket`
  describing a container as the bound bills it. `validation.ValidateResult` checks both with
  its own copy of the formulas.
- **`domain.Dimensions.ExactDimensionalWeight`**, the dimensional weight as an exact integer.
- **`hull.MaximumVertices`**, the vertex cap.
- **Checkout and fulfilment examples**: `examples/checkout` maps a cart onto a request and reads
  the parcels back; `examples/fulfilment` chains a policy decision, a pack, the validator and
  a quote per parcel.

### Changed

- **`validation.ValidateResult`** checks a bag's bottom gusset and standing frame, and the
  bounds of the two weight-priced objectives.

## [1.10.0]

Answers every request the way Packvium 1.10.0 does in the other languages, checked byte for
byte against the 1.10.0 conformance corpus: 486 packing requests, 19 refusal cases, 76
commerce cases, the execution plan of every expected result, 511 operational-artifact cases,
152 plan-revision cases, 382 malformed requests and 57 valid edge cases, the 3
unsupported-placement and 12 unpacked-reason requests every engine must answer alike, the 8
nested-beam cases and every case of the full result-validation suite. Every 1.9.0 expected
result keeps its placements and score; five now report the bound that proves them, and two of
those are `optimal`.

Check these before upgrading:

- **`units` is closed.** A key other than `length` is `invalid_request` / `not_allowed` at
  `/units/<key>`; `{"length": "cm", "weight": "kg"}` used to read bare weights as grams.
  `validation.ValidateResult` refuses such a request as a `contract` `MalformedResult`.
- **A result without `placement_id` no longer validates.** `ValidateResult` recomputes every
  placement's id and reports `placement_id_mismatch` on a result a 1.9 engine produced, and
  `duplicate_placement_id` when two share one. Re-pack, or judge it with the 1.9 validator.
- **Locks resolve by `placement_id`.** Every execution-plan step carries its placement's id,
  `locks.LocksFromPlan` reads it, and `locks.ResolveWithLocks` resolves a lock that names one
  by it, not by its container index, a container's position in the result's emitted order.
- **Artifact exports refuse an integer past 2^53 - 1** with `number_out_of_range`, where they
  clamped it.
- **New refusals.** A pallet overhang beside access directions, axles, obstacles, a cut-to-
  measure box, a void-fill reserve or any `stop_index` is `unsupported_feature`, and beside a
  flat bag a request error; a fixed placement whose `placement_id` does not name its own box is
  `invalid_fixed_placement`; a signed rotation code on anything but a convex hull, and an
  item left with no rotation once `keep_upright` has kept the upright codes, are refused at
  `allowed_rotations`; a `currency` that is not an ISO 4217 code, and a rate table priced in
  another currency than the request, are refused at their pointers. A made-to-measure box with
  a void-fill reserve is now answered, where it was `unsupported_feature`.

### Added

- **Pallet overhang.** `domain.ContainerSpec.PalletOverhangLimit` (`domain.NewOverhangLimit`,
  `domain.OverhangLimit`) lets a load pass the deck; only the deck bears weight, and the pallet
  is billed and handed up at the larger of its declared footprint and its achieved size.
  `Container.Deck`, `Container.SolvingFrame`, `Container.DeckAlone` and
  `Container.DeclaredInner`; `domain.Deck` with `X`, `Y`, `X2`, `Y2`, `Length`, `Width`,
  `AsBox`, `ContactArea`, `OverhangUsed` and `CentringOffset`; `domain.FloorSupportRatio`,
  `domain.PalletBilledDimensions` and `Placement.Shifted`.
- **Gusseted bags.** `domain.GussetedBag` with `ContainerSpec.SideGussetDepth`
  (`Container.SideGussetDepth`, `Container.SideGussetTicks`); `domain.GirthAdmitsWithGusset`
  and `domain.FitsBagAlone`.
- **Currency.** `packer.Packer.PackWithCurrency`, `domain.RateTable.WithCurrency` and
  `Currency`, `result.PackingResult.Currency` and `WithCurrency`, and
  `serialization.DecodedRequest.Currency`. The code is echoed by the result and every
  alternative and never scored.
- **Placement ids.** `domain.PlacementID`, `Placement.PlacementID`,
  `FixedPlacement.PlacementID`, `WithPlacementID` and `DerivedPlacementID`;
  `locks.NewPlacementLockWithID` and `PlacementLock.PlacementID`.
- **24 rotations for convex hulls.** `domain.EveryRotation`, and `Rotation.IsSigned`,
  `IsUpright` and `TableIndex`; rotation ties break by table order.
- **Nested beam.** `nested.PackWithBeam(items, levels, width)` keeps the `width` best chains
  between levels, at most L * width * (T + 1) level packs; width 1 is `nested.Pack`, answer for
  answer, and a width below 1 is `nested.ErrBeamWidth`.
- **Cut boxes in plan revisions.** `revisions.StockCutBoxes` turns a made-to-measure box an
  approved plan already cut into a stock container `<type>@<revision>#<instance>`;
  `DeriveRevision` applies it, and `VerifyRevisionChain` reports `artifact_required` when such a
  revision is checked without its artifact.
- **Three more certified bounds.** `maximum_value`, `open_dimension_height` and
  `maximum_volume` state `optimality.lower_bound` and the gap.
  `algorithm.ObjectiveBoundFromNormalised` and `algorithm.ValuedInstance` compute them from
  instances that carry a value.

### Changed

- **`domain.ParseRotation` accepts the 18 signed codes**, and `serialization.CurrentlyUnsupported`
  is empty: every field the schema names is implemented.
- **A made-to-measure box keeps its void-fill reserve**: when the tight box would break it,
  the box is cut at the next size up that keeps it.
- **`validation.ValidateResult`** checks signed rotations on hulls, a pallet's deck support,
  centre of gravity and achieved size, a box cut larger to keep its reserve, `currency`
  (`currency_mismatch`), a gusseted bag's girth and the three new bounds.

## [1.9.0]

Answers every request the way Packvium 1.9.0 does in the other languages, checked byte for
byte against the 1.9.0 conformance corpus: 473 packing requests, 12 refusal cases, 76
commerce cases, the execution plan of every expected result, 494 operational-artifact cases,
102 plan-revision cases, 304 malformed requests and 42 valid edge cases, the 3
unsupported-placement and 12 unpacked-reason requests every engine must answer alike, and
every case of the full result-validation suite. Every 1.8.0 expected result keeps its bytes.
Each result's alternatives equal the reference's, and every fixture of a cover of the corpus
gets the same answer when its measures are written in other units.

Check these before upgrading:

- **New refusals at the admission ceilings.** A length past 2^53 - 1 ticks, or a box whose
  sides enclose more than 10^30 cubic ticks, is `invalid_request` / `above_maximum` at its
  pointer. A weight, and every item's weight times its quantity plus the heaviest container
  tare, may be at most 2^63 - 1 ticks; a weight written as a JSON number past 2^53 - 1 must be
  written as a string.
- **A side that reads as zero ticks is refused** as `invalid_value`, `must be positive`, at
  its pointer. A cut-to-measure step keeps its own rule; `outer_allowance` may be zero.
- **Obstacles are checked against their container.** An obstacle box, and each of its
  `additional_boxes`, that lies outside the container is `invalid_value`,
  `lies outside inner_dimensions`, at that box's pointer.
- **`validation.ValidateResult` accepts a deck on piers.** `top_load_exceeded` now holds
  `max_top_load` against the whole stack an item bears, shared among several bearers by
  contact area, and names the overloaded bearer; the rule that held an item's whole weight
  against each bearer's limit is gone. A result can newly carry
  `centre_of_gravity_unsupported`.

### Added

- **Exact areas.** `domain.Area` holds an area in square ticks exactly, without allocating:
  `domain.AreaOf`, `Dimensions.ExactBaseArea`, `Box.ExactOverlapAreaXY`,
  `constraint.ContactEdge.ExactArea`, `constraint.DirectSupport.ExactArea`,
  `DirectSupportView.ExactSupportingArea`, and the sort-key parts `algorithm.Area` and
  `algorithm.NegatedArea`. `Area.Ratio` is the correctly rounded quotient.
- **Exact measure readers.** `units.LengthTicksOf`, `units.ParseLengthTicks`,
  `units.WeightTicksOf` and `units.ParseWeightTicks` return a measure's ticks as a
  `*big.Int`, so a value past the 64-bit range can be refused with the ceiling it passed.
- **Nesting columns.** `domain.ColumnLayers`, `domain.ColumnLayerZ` and
  `domain.NestedOverlap`, and `domain.LatticeLayer` for a lattice index.
- `algorithm.Deadline.Share(weight, total)`, a weighted share of what is left;
  `constraint.LoadUnit.FootprintTicks2`, a compressible item's own footprint.

### Changed

- **Kilometre-scale requests are answered exactly.** Areas, volumes, support ratios and the
  lattice arithmetic no longer pass through a 64-bit product, so a request whose areas or
  volumes pass an int64 gets the reference's answer where it was refused; `support_ratio`
  and `volume_utilization` are the correctly rounded quotient.
- **A compressible item bears its load on its own footprint**, not its envelope's: under a
  clearance the crush check, the compressed height and the occupied volume use the item's
  own sides, in the packer and in `ValidateResult`.
- **Nesting under a clearance shares the items' own overlap, and a deep column nests in
  pairs**, in the packer, the lattice and `ValidateResult`.
- **A plan beam compares every container type.** A `container_plan_beam_width` above 1 runs
  at least width times types trials whatever `container_plan_node_limit` says.
- **`ValidateResult` checks the centroid**: under a `minimum_support_ratio` above 0, an item
  resting on at most half its base must keep its base centroid inside the convex hull of
  its contact areas.
- **`quality` gives the late-type neighbourhoods one start's share of the clock between
  them**, so twenty item types no longer halve every other start's time.
- **Obstacle input.** `additional_boxes` measures are read like every other length; an
  obstacle `origin` that is not an object is `wrong_type`; a null `origin` or coordinate is
  zero and a null `additional_boxes` is empty.
- **Commerce policies.** A non-string value tested with `in` or `not_in` against text or an
  object is not a member, where it failed the evaluation; a negative
  `request.resolved_at` is a `*commerce.InputError`.
- **The block solver finds a block's supporters once per commit**, O(m + b·s) where it was
  O(b·m); answers are unchanged.

### Deprecated

- `Dimensions.BaseArea`, `Box.OverlapAreaXY` and `DirectSupportView.SupportingArea`, which
  panic past the int64 range, and the `Area int64` fields of `constraint.ContactEdge` and
  `constraint.DirectSupport`, which saturate there. Use the exact variants above.

### Fixed

- **`algorithm.MaxBoundSum` and `algorithm.MaxBoundValue` are copies.** Assigning to them
  changed the ceilings the packer withholds a bound at; the packer now reads private limits.
- **A narrow nesting item under a clearance** no longer reports a negative
  `used_volume_ticks3`, and a deep nesting column no longer gets an answer `ValidateResult`
  refuses.
- **A request whose items weigh past the weight ceiling** is refused at admission; it failed
  while its result was written.

## [1.8.0]

Answers every request the way Packvium 1.8.0 does in the other languages, checked byte for
byte against the 1.8.0 conformance corpus: 457 packing requests, 12 refusal cases, 55
commerce cases, the execution plan of every expected result, 478 operational-artifact cases,
102 plan-revision cases, 238 malformed requests, the 3 unsupported-placement and 12
unpacked-reason requests every engine must answer alike, and 5,554 result-validation cases.
427 of the 1.7.0 expected results change, each only in the fields below.

Check these before upgrading:

- **A consumer that treats only `feasible` as success must also accept `optimal`.** A
  complete result whose score attains its lower bound is now `status: optimal` with
  `optimality.code: proven_optimal`.
- **An effort budget names a stop.** `effort_limit_reached`, `effort_limit` and a start's
  `truncated` mean the budget refused work the search still had; under an `effort_budget`
  each start is no longer given a slice of `time_limit_ms`.
- **A boolean field takes only `true`, `false` or `null`.** `keep_upright: "no"` and the like
  are refused instead of read by truthiness.

### Added

- **The optimality lower bound and the gap in every result.** Under the `default` and
  `lowest_cost` objectives each result, and each entry in `alternatives`, carries
  `optimality.lower_bound`, in the result's own score order, through the first position the
  score misses, and on that position `gap_key`, `absolute_gap` and an unreduced
  `relative_gap`. The bound is computed once per pack from the request alone, over every
  instance, fixed placements included, before the first solver runs. It is withheld, and the
  pack still answers, for any other objective, a custom solution scorer, a made-to-measure
  container, or a request whose sums pass the declared ceiling. In Go the bound and the
  statement are `algorithm.ObjectiveBoundFor` and `algorithm.StatementOf`, and the result
  types gain `PackingResult.WithStatus` and `PackingResult.WithOptimality`.
- **`validation.ValidateResult` checks the bound.** It recomputes the request's lower bound
  with its own copy of the formulas and reports `optimality_bound_mismatch`,
  `optimality_gap_mismatch`, `score_below_bound` and `unproven_optimality_claim`; `status:
  optimal` is accepted only for a complete result that attains the bound. A result without
  `lower_bound` stays valid.

### Changed

- **`optimal` comes only from attaining the bound.** An exhaustive `exact_small` search alone
  no longer makes a result `optimal`; `RawSolution.Exhaustive` stays as a hint for custom
  scorers and selectors.
- **An effort budget no longer slices the clock.** Under an `effort_budget` every start gets
  all the time that is left, so `time_limit_ms` fires only for the whole pack and sets
  `time_limit_reached`. A start that finishes on exactly its budget is `complete`, and no
  `algorithm.metrics` counter ends above its limit. Read `termination.any_start_truncated`
  when an answer must not depend on the budget.
- **`keep_upright`, `stackable`, `must_be_on_floor` and
  `configuration.require_placement_coordinates`** refuse any value other than `true`,
  `false` or `null` as `invalid_request` / `wrong_type`, `must be a boolean`, at the value's
  pointer. `ValidateResult` refuses such a request as a `contract` `*MalformedResult` naming
  the field, and reads `null` as the default.
- **`units`.** `locks.ResolveWithLocks` now admits the unit before it reads any item, as a
  pack does: a `units` that is not an object is `wrong_type` and a `units.length` outside its
  list is `invalid_unit` at `/units/length`. `ValidateResult` reads `units: null` and
  `units.length: null` as millimetres, and refuses a non-object `units` or an unknown
  `units.length` as `contract`.
- **The axle check is O(1) per candidate.** The placed load is summed once per candidate
  scan (`constraint.PlacedAxleTotals`, `constraint.Context.WithAxleTotals`) instead of once
  per candidate; answers and counters are unchanged.

### Deprecated

- `algorithm.SearchStats.ObjectiveLowerBound` and `SetObjectiveLowerBound`: the engine no
  longer records a bound there. Read the result's `optimality`, or call
  `algorithm.ObjectiveBoundFor`.

### Fixed

- **A pack whose bound passes the declared ceiling is answered.** Under `quality` or
  `exact_small` such a request failed the whole pack with `*algorithm.BoundOverflowError`;
  the bound is now withheld instead.
- **`solvers: ["homogeneous_blocks"]` packs under `fast` and `balanced`.** The named solver
  read those profiles' node limit of one and stopped before its first block, placing
  nothing; it now carries the 100 000-node bound the added block start already had. Its node
  limit is no longer reported as `time_limit`.
- **`units.length: null` means millimetres.** It was refused as an unsupported length unit.

## [1.7.0]

Answers every request the way Packvium 1.7.0 does in the other languages, checked byte for
byte against the 1.7.0 conformance corpus: 451 packing requests, 12 refusal cases, 55
commerce cases, the execution plan of every expected result, 472 operational-artifact cases,
102 plan-revision cases, 207 malformed requests, the 3 unsupported-placement and 12
unpacked-reason requests every engine must answer alike, and 5,451 result-validation cases.
Every 1.6.0 expected result keeps its bytes.

### Added

- **`validation.ValidateResult(request, result)`** judges any engine's result against its
  request, both as JSON text, and returns the reference validator's issues: the same codes
  and details, in the same order (`[]validation.ResultIssue`). It recomputes units,
  geometry, support, load, reserves and the objective from the documents alone. Documents it
  cannot judge are refused with a `*validation.MalformedResult` of kind `contract` or
  `shape`. Support, void-fill reserve and compression ratios are judged in parts per million
  exactly as the solvers convert them.
- **`*domain.ObjectRefusal`.** A model constructor that refuses a value (`domain.NewItem`,
  `domain.NewContainer`, `domain.NewRateTable`, `domain.NewMadeToMeasure`, `config.New`, a
  measure) now says why with the request schema's reason (`below_minimum`, `invalid_value`,
  `not_allowed`, `negative_measure`, `invalid_unit`, `wrong_type`, ...). Its message is the
  text the constructor returned before.

### Changed

- **`quality` looks ahead in the block solver.** Each round completes its four leading blocks
  greedily and commits the one whose completion ranks best, within 64 times
  `container_plan_node_limit` lattice nodes. The answer is never worse than the greedy one;
  under a tight effort budget the block start can now report `truncated` where it reported
  complete.
- **Every closed vocabulary of the request schema is refused as `not_allowed` at its own
  pointer:** `allowed_rotations`, `shape_type`, `ground_contact_rule`,
  `configuration.solvers`, the output and dimensional-weight units and a fixed placement's
  `orientation`. `ticks` is refused as an output unit. A `nesting_height` not below the
  item's height is `invalid_value` at its pointer. These were refused before without a
  pointer, or as another kind of error.
- **A measure's unit is matched ignoring case and surrounding space**, at every measure
  (output and dimensional-weight units stay the exact lower-case codes), and a request with
  no `output` block is written in its own `units.length` (`tick` writes `mm`).
- **Several mistakes in one request are refused for the first in one documented order**:
  unsupported fields, units, output units, configuration, each item, item ids, each
  container, container ids, fixed placements.
- **A request built from domain objects is refused exactly as its JSON would be.**
  `Packer.PackWithFixedPlacements` checks the request in the JSON order and names the field:
  a count past 2^53 - 1, an empty stacking group name, a repeated id, a fixed placement with
  an empty id or a container instance below 1 (`domain.NewFixedPlacement` no longer refuses
  that itself).

### Fixed

- **`covered` ground contact counts only boxes the item rests on.** A neighbour touching a
  corner along an edge carried nothing but counted as covering it.
- **A route-order violation names the lowest-index blocker**, the one every engine names.
- **An axle-balanced candidate point already offered is not offered again**, and floor
  positions are scanned in ascending order. Only the counted effort could change.
- **A negative `seed` shuffles as the other engines shuffle it.**
- Tall stacks are walked iteratively: no recursion depth grows with the height of a stack.
- When two block-solver answers tie on everything else, they are ordered by their
  placements field by field, as the other engines order them.

## [1.6.0]

Answers every request the way Packvium 1.6.0 does in the other languages, checked byte for
byte against the 1.6.0 conformance corpus: 435 packing requests, 12 refusal cases, 55
commerce cases, the execution plan of every expected result, 456 operational-artifact cases,
102 plan-revision cases, 177 malformed requests, and the 3 unsupported-placement and 9
unpacked-reason requests every engine must answer alike.

### Added

- **Boxes cut to measure.** `domain.NewMadeToMeasure` and `ContainerSpec.MadeToMeasure` turn
  a container into an on-demand box machine: `InnerDimensions` is the largest box it cuts,
  the machine adds its smallest box, cut step, board price and weight per square metre, and
  an outer allowance. Each trial packs into up to four boxes sized from the items, smallest
  first, and keeps the first that takes everything. The packed container is the fabricated
  box, priced and weighed as it ships; `PackedContainer.AchievedDimensions` is its contents'
  extent. A JSON request that gives such a container axles, obstacles or a void-fill reserve,
  or fixes a placement in it, is refused as an unsupported feature.
- **Flat bags.** `ContainerSpec.DeformableBoundary = domain.FlatBag` reads `InnerDimensions`
  as a mailer's flat length, flat width and largest thickness, and admits a load only when
  length plus thickness and width plus thickness fit the bag. Dimensional weight is billed on
  the load's achieved dimensions.
- **Stacking groups.** `ItemSpec.StackingGroup` and `ItemSpec.AcceptsStackingGroups` say which
  item may rest directly on which; an item with no group may not rest on a constrained one,
  and `Stackable = false` still wins.
- **The `maximum_volume` objective** (`algorithm.MaximumVolumeSolutionScorer`) ranks the share
  of the requested volume left behind ahead of the number of pieces; the beam, block, exact and
  container-plan searches rank their partial states the same way.
- **A warning for items that rest on nothing.** With the default `MinimumSupportRatio` of 0, a
  result whose placements stand above the floor on nothing ends its `Warnings` with
  `unsupported_placements: N placement(s) rest on nothing above the container floor; set
  configuration.minimum_support_ratio above 0 to require support`. No answer changes.
- The JSON request API reads `container.made_to_measure`, `container.deformable_boundary`,
  `item.stacking_group` and `item.accepts_stacking_groups`, refuses each malformed one with the
  other engines' code, reason, field and message, and writes `achieved_dimensions` and
  `made_to_measure.{cost_minor, tare_weight}` on the containers that have them.

### Changed

- **`fast` and `balanced` try the block solver as one more start** on a multi-type load, capped
  at 100,000 lattice nodes per enumeration, and keep its answer only when it is strictly better
  than every one of their own starts. Answers can therefore change, never for the worse; the
  result's `termination.starts` lists the added start.
- **An unpacked item names the limit that left it out.** An item a fresh container would take,
  but none is left, reports `container_inventory_exhausted`; one that overloads an axle
  wherever it stands alone reports `axle_overloaded`. Both are `inferred`. Code that matched
  `no_feasible_placement` for these cases must match the new reason.
- **`quality` counts a `convex_hull` item by its own solid, not its box,** when it ranks its
  beam and when it bounds a container plan. Two wedges that fit one crate together are no
  longer counted as needing a crate each.
- **The exact solver ranks volume first under `maximum_volume`.**
- The block solver counts a group of lattice nodes at once instead of one node at a time,
  stopping on the same node under every limit.

### Fixed

- **`quality` refines a winning late-type ordering with a wide beam again.** When the best
  start so far is a late-type neighbourhood (an ordering with one item type moved last), the
  final beam refinement of it now keeps up to four candidates per item and four container
  plans, or the profile's own width if that is smaller. In 1.5.0 that refinement ran with a
  width of one, so it only repeated the ordering it was meant to improve. A `quality` answer
  can therefore differ from the one 1.5.0 gave.

## [1.5.0]

Answers every request the way Packvium 1.5.0 does in the other languages, checked byte for
byte against the 1.5.0 conformance corpus: 402 packing fixtures, 6 refusal cases, 55
commerce cases, the execution plan of every golden result, 423 operational-artifact cases,
102 plan-revision cases and 131 malformed requests. Every 1.4.0 golden result keeps its bytes.
Packvium 1.5.0 is also a hosted API; that service is built on the libraries and is not part of
this module.

### Added

- **Weight rebalancing.** `packer.RebalanceWeight` evens out the payload of a finished
  multi-container packing: one item at a time, from the heaviest container to a lighter one,
  each move kept only when the item has a real place in its new container and the whole
  packing still passes the independent validator. It never adds a container, drops an item or
  moves a fixed placement, and under a landed-cost objective it refuses what `Pack` refuses.
  `packer.DefaultRebalanceOptions` is 64 moves within one second.
- `artifacts.ReplayLevel`: `exact` or `not_guaranteed`, the replay promise an artifact of a
  result would make, without building the artifact.
- Six examples, each printing what its Python counterpart prints: `errors`,
  `fixed_placements`, `limits`, `rebalancing`, `reproducibility` and `trucking`.

### Changed

- The `serialization` and `execution` examples send `solver_profile` and `alternatives`,
  not `profile` and `top_k`, which are now refused.
- The single-container beam skips a candidate that cannot beat the incumbent before building
  its placement signature, and reads its volume and weight bound from prefix sums with a
  binary search; the maximal-space containment scan stops at the first space that starts
  higher. Answers are unchanged.

### Fixed

- **A misspelt `configuration` or `effort_budget` key is refused** with reason `not_allowed`
  and its pointer (`/configuration/profile`) instead of being ignored, so the request no
  longer runs on defaults. `parallel` is refused the same way. An unknown `objective` or
  access direction is `not_allowed` with its pointer, and a fixed placement or point with an
  extra key "cannot carry" it, in the words of every other engine.
- A list or object `seed` is refused with the other engines' message, and `solvers` that is
  a number or boolean is "not iterable"; an empty object of solvers is accepted as none.
- **The quality profile runs the reference's refinement starts.** After its greedy starts it
  now re-runs the best extreme-point answer once per item type with that type moved to the end
  of the order, and then as a beam, as the other engines do; before, it ran a beam over the
  first two extreme-point orders instead. A quality request can therefore get a different,
  and the reference's, answer; every golden result keeps its bytes.
- **The block solver reports the support its members really have.** A block set on a smaller
  one overhangs it; the bottom layer of each block now reports the share of its base that
  rests on something instead of 1.0. The block solver also leaves a request that sets
  `minimum_support_ratio`, and compressible items, to the per-item search.

## [1.4.0]

Answers every request the way Packvium 1.4.0 does in the other languages, checked byte for
byte against the 1.4.0 conformance corpus: 400 packing fixtures, 6 refusal cases, 55
commerce cases, the execution plan of every golden result, 421 operational-artifact cases,
102 plan-revision cases and 122 malformed requests. Every 1.3.0 golden result keeps its bytes.

### Added

- **Fixed placements.** A request's `fixed_placements` pins items already loaded or locked
  in place: item type, container type and instance, the physical origin a result reports,
  and an orientation (`domain.FixedPlacement` and `packer.PackWithFixedPlacements` with
  domain objects). Fixed items take the first instances of their type, their containers open
  first and are always kept, and the solve packs around them with their weight, support and
  top load counted. They come back marked `"fixed": true`. A fixed set that is not a valid
  packing on its own, or an entry that is not the schema's shape, is refused before any
  search with `invalid_fixed_placement`; nothing is coerced. The validator refuses an answer
  that drops, moves or invents a fixed placement.
- **Plan revisions.** Package `revisions` builds and audits `packvium-plan-revision/v1`, an
  append-only chain: each revision names its parent and the artifact it replaced by SHA-256
  over RFC 8785 bytes, records the events observed against that artifact (`item_missing`,
  `container_substituted`, `placement_locked`, `placement_verified`) and carries the request
  they produce. `revisions.VerifyRevisionChain` reports a broken parent link, a gap in the
  event sequence, an edited request and a swapped artifact. It calls no solver, validator or
  clock.
- **Revision outcomes.** Package `intelligence/revisionoutcomes` records a revision's events
  in the outcome ledger, as the new `item_missing` and `placement_verified` event types among
  others, so what happened on the dock becomes evidence for the historical evaluation.
- **Structured request errors.** A request no engine may answer is refused with a
  `*domain.InvalidRequestError`: `Code` `invalid_request` (or `invalid_fixed_placement`), a
  `Reason` from a closed set, the RFC 6901 pointer of the bad value in `Field`, and the same
  message as every other engine, such as `invalid_request: /items/0/quantity: must be at least 1`.
- `examples/revisions`, and `cmd/packvium-revision-probe`, the batch probe the suite's
  revision and request-error conformance runs drive.

### Changed

- **Container ids number each type from 1 in quality answers.** The container-plan beam
  numbered containers with one counter across types, so a crate opened before a box made it
  `box#2`; it is now `box#1`, as in the other engines. Only ids of answers opening more than
  one container type change; placements, counts and scores do not.
- An integral float (`100.0`) is accepted as a whole length or weight, as JavaScript cannot
  send anything else for `100`; a fraction is still refused.
- The single-container beam sorts the later items' volumes and weights once per level rather
  than once per candidate. Answers are unchanged.

### Fixed

- A request is read in the reference's order, so one with a malformed policy and a malformed
  item is refused for the policy. An obstacle origin axis given as `null` is refused rather
  than read as 0, an obstacle `id` given as `null` is accepted as the other engines accept it,
  a list or object among an item's or container's tags is refused, and `units.length: null`
  is refused with `unsupported length unit: None`.
- **Numbers below their floor are refused.** A negative length or weight, a quantity, limit
  or ratio below the request schema's minimum, a zero or negative `max_containers`,
  container `max_items` or effort-budget limit are refused with the field they belong to,
  where some were answered before.

## [1.3.0]

Answers every request the way Packvium 1.3.0 does in the other languages, checked byte for
byte against the 1.3.0 conformance corpus: 398 packing fixtures, 6 refusal cases, 55
commerce cases, the execution plan of every golden result and 419 operational-artifact
cases. Packing results and the plan of every golden result are unchanged from 1.2.0.

### Added

- **Operational artifacts.** Package `artifacts` builds `packvium-operational-artifact/v1`
  from a request, a validated result and optional loading orders (`artifacts.Build`, or
  `artifacts.FromJSON` from JSON text): the execution plan unchanged, container and box
  sizes as tick strings, the result's rendered values for a work order, and provenance --
  the request itself, the catalogs, the deterministic part of `result.algorithm` and whether
  a replay is guaranteed to be exact. `artifacts.ExportJSON` (RFC 8785),
  `artifacts.ExportCSV` (RFC 4180) and `artifacts.ExportWorkOrderHTML` (one self-contained
  page to print) are byte-identical to the other engines' exports. A refusal is an
  `*artifacts.Error` with a code from the closed set every engine shares. Like the plan, the
  package calls no solver, validator, renderer or clock.
- `examples/artifacts`, and `cmd/packvium-artifact-probe`, the batch probe the suite's
  artifact conformance run drives.

### Changed

- `execution.CanonicalPlanJSON` writes RFC 8785 canonical JSON, the form the artifact uses:
  keys in UTF-16 order, numbers as JavaScript writes them (`1.0` is `1`), U+2028 unescaped.
  The bytes of every plan an engine emits are unchanged; a plan carrying a number beyond
  2^53 - 1 or a string that is not UTF-8 is now refused with a `*execution.PlanError` whose
  new `Code` field names the rule.
- A pinned catalog, tariff or policy-rule version is found by its position instead of a scan
  of the history, and a two-axis Pareto report sorts once instead of comparing every pair of
  candidates. Answers are unchanged.

## [1.2.0]

Answers every request the way Packvium 1.2.0 does in the other languages, checked byte for
byte against the 1.2.0 conformance corpus: 398 packing fixtures, 6 refusal cases and 55
commerce cases. Packing results are unchanged from 1.1.0.

### Added

- **Execution plans.** Package `execution` turns a validated result into a plan an
  operator can follow (`execution.BuildPlan`, format `packvium-execution-plan/v1`): what the
  solver decided under `facts`, every sentence under `presentation` with the fields it
  cites, placements referenced by item type, orientation and exact tick position, runners-up
  explained by the first score index where they differ, and unplaced items with their proof
  level unchanged. A step order is used only when you pass one; without it the plan says
  `unavailable`. It calls no solver, no validator and no clock, and
  `execution.CanonicalPlanJSON` is byte-identical to the other engines' plan for each of the
  398 golden results.
- **Operator locks.** Package `execution/locks` re-solves a request with chosen placements
  pinned, read from the plan's own placement references (`locks.LocksFromPlan`) or built
  with `locks.NewPlacementLock`. A lock is an ordinary placement constraint on the usual
  solve path: it reserves its slot against other instances of its item type and can refuse
  nothing else, so the re-solve runs under the same independent validation and every policy
  rule the request carries. `locks.ResolveWithLocks` returns a separate result beside the
  approved one, reports whether each lock was honoured (`Preserved`, `Missing`), and refuses a
  self-contradictory lock set with `*locks.LockSetError` before any solve.
- `serialization.PackWithExtensions`, to pack a request with your own extensions; they are
  added to the constraints the request's `policy` compiles to, never substituted for them.
  `serialization.DecodeItems` reads a request's item types alone.
- **Scenario comparison and recommendations.** Packages under `intelligence/`:
  `intelligence/pareto` (dominance and a per-profile Pareto report that names a winner only
  when one result survives), `intelligence/simulation` (version-pinned scenarios over an
  order corpus, compared order by order), `intelligence/recommendations` (a proposal built
  from the orders both arms packed, suppressed below the evidence bar you set, published only
  through an explicit approval), `intelligence/outcomes` (an append-only ledger of shipment
  outcomes with a closed field list per event type and corrections that supersede) and
  `intelligence/holdout` (replay against decisions recorded after a split instant, with your
  independent validator judging every packing before any metric is compared). None of them
  reads the clock or packs anything itself.
- `commerce.NewCatalogRegistry`, `commerce.NewPolicyRegistry`, `commerce.NewPolicyPredicate`
  and the registries' `Publish` methods, so an approved recommendation publishes through the
  same append-only registries a commerce document loads into.
- `examples/execution`, which also pins a box with an operator lock and shows both ways a lock
  can fail, and `examples/intelligence`.

### Changed

- The beam keeps only the candidates it can use while it searches instead of sorting every
  feasible placement, and the top-load check reuses the settled load order of the placements
  already in the container. Results, counters and statistics are unchanged.
- The examples set a 60 s time limit as a safety fuse, so a busy machine cannot change
  their output.

## [1.1.0]

Answers every request the way Packvium 1.1.0 does in the other languages, checked byte for
byte against the 1.1.0 conformance corpus: 398 packing fixtures, 6 refusal cases and 55
commerce cases.

### Added

- **Container doors.** `container.access_directions` (`domain.ContainerSpec.AccessDirections`)
  names the walls a container is unloaded through. With doors stated, nothing due at a later
  stop may block an earlier item's way out through them. Doors are validated against the six
  faces and kept in canonical order; without them the rule stays off and results are as in
  1.0.x.

### Changed

- `container.pallet_overhang_limit` is reserved by the 1.1.0 contract and refused with
  `unsupported_feature` until an engine implements it.
- Faster candidate search: rules that cannot fire for an item are skipped once per search,
  and collision and surface queries use the spatial grid. Results are unchanged.

## [1.0.1]

### Changed

- **The module path is now `github.com/packvium/packvium-go`**, because the repository moved
  to the `packvium` organization. Change your imports from `github.com/toxakara/packvium-go`
  to the new path. The code and the results are identical to 1.0.0. Version 1.0.0 is
  still available under the old path, but it will not receive updates.

## [1.0.0]

First release of Packvium for Go. It is a full Go reimplementation that answers every request
the way Packvium 1.0.0 does in the other languages, checked byte for byte against the 1.0.0
conformance corpus: 396 packing fixtures, the refusal cases and 55 commerce cases.

### Added

- `packer.Packer` with the fast, balanced, quality and exact-small profiles, all six
  objectives, multi-container and nested packing, and an independent validator for every
  result.
- Exact lengths and weights (`units.Length`, `units.Weight`, `domain.DimensionsOf`) with no
  floating point in geometry.
- The JSON request and result contract (`serialization.Pack`, `serialization.EncodeResult`)
  and a command-line program: `go run github.com/packvium/packvium-go/cmd/packvium < request.json`.
- Package `commerce`: quotes, eligibility policy and catalog versions, with `cmd/packvium-commerce`.
- Nine runnable examples under `examples/`, each checked by the test suite.

Requires Go 1.13 or newer. No dependencies outside the standard library.
