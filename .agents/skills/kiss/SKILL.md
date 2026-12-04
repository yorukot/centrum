---
name: kiss
description: Apply KISS (Keep It Simple, Stupid) when designing, implementing, debugging, refactoring, or reviewing software and system architecture. Choose the simplest maintainable solution that meets real requirements; challenge unnecessary abstractions, dependencies, configuration, layers, and infrastructure. Use for coding and technical design decisions, not code-golf or cutting essential safeguards.
---

# KISS — Keep It Simple, Stupid

## Goal

Minimize the complexity a future maintainer must understand to safely change the system, **while fully satisfying current requirements and constraints**.

Optimize for understandable behavior, clear ownership, few moving parts, and a small change surface. **Do not optimize for the fewest lines, files, functions, or abstractions.** A longer explicit solution can be simpler than a short clever one.

## Non-negotiables

- Correctness, security, data integrity, relevant performance requirements, compatibility, and operability are part of the problem—not optional complexity.
- Follow established project conventions unless they create a demonstrable problem. Do not introduce a competing pattern without a reason.
- Prefer explicit behavior over cleverness, implicit side effects, magic, and broad configuration.
- Keep related behavior together; separate responsibilities when doing so actually reduces coupling. Neither a giant file nor a layer per function is inherently simple.
- Treat future requirements as real only when they are specified, strongly evidenced, or expensive/unsafe to defer. Do not build speculative extensibility.
- Simplicity is measured by the whole system, including callers, tests, deployment, operations, and the cost of future changes—not just the edited function.

## Decision process

Apply this proportionally. For a trivial task, make these judgments silently; do not produce an architecture essay.

### 1. Identify the necessary behavior

Establish the observable outcome, invariants, existing contracts, and hard constraints. Distinguish **must have now** from **might need later**. If a consequential requirement is genuinely ambiguous, clarify it; otherwise use the narrowest reasonable assumption and state it if material.

### 2. Understand the existing path

Read the relevant code and nearby conventions before proposing a solution. Look for a direct way to extend what already works. Avoid unnecessary repo-wide exploration and unrelated cleanup.

### 3. Start with the direct solution

Prefer the smallest coherent end-to-end change that solves the actual problem. For nontrivial choices, compare the direct solution with at most one or two materially different alternatives. Select based on total complexity, not perceived sophistication.

Before adding any new **abstraction, interface, dependency, layer, configuration option, state, service, cache, queue, event bus, or general framework**, ask:

1. Which *current, concrete* requirement or demonstrated failure needs this?
2. What complexity does it remove for its callers or operators?
3. Could existing primitives handle it clearly enough?
4. What new concepts, failure modes, coordination, and maintenance obligations does it introduce?
5. Is it easy to introduce later if a real need emerges?

**Default to not adding it** when the justification is hypothetical or the trade-off is unfavorable. This is a default, not a ban.

### 4. Draw boundaries around real responsibilities

- Prefer a small, domain-meaningful API over many generic extension points.
- Put rules in one authoritative place when they must remain consistent; avoid duplicating business invariants or security checks.
- Do not extract an abstraction solely because two code blocks look similar. Wait until their semantics and variation are understood. Small duplication can be cheaper than the wrong abstraction.
- If an existing abstraction now needs flags, exceptions, and conditionals for different callers, consider splitting or inlining it rather than adding more knobs.
- Avoid layers that merely forward calls or rename types without enforcing a useful boundary.
- Prefer simple, well-supported dependencies when they remove substantial real complexity; do not reimplement difficult, security-sensitive, or foundational functionality merely to avoid a dependency.

### 5. Implement without widening scope

Write the straightforward path first. Make data flow, state transitions, errors, and side effects visible. Minimize unnecessary changes to public APIs, files, deployment components, and cross-module contracts. Preserve existing behavior outside the requested scope.

Use the simplest adequate mechanism for the actual load, reliability, and consistency requirements. Do not prematurely distribute, parallelize, cache, or make operations asynchronous. Conversely, use transactions, isolation, retries, or stronger boundaries when correctness demands them.

### 6. Verify and simplify

Test the observable behavior and important failure paths using the project's normal checks. Add focused tests where they protect meaningful behavior; avoid elaborate test scaffolding that mainly verifies implementation details.

Then perform a **deletion pass**:

- Can an added layer, type, option, branch, dependency, or helper disappear?
- Can an existing standard or local pattern replace custom machinery?
- Are names, control flow, and ownership obvious without extensive explanation?
- Did this change introduce a second source of truth or an unnecessary new concept?
- Is the result still correct, secure, and adequately tested after simplifying?

Remove unnecessary pieces. Do not delete safeguards merely to make the diff smaller.

## Review rule: complexity must earn its place

When reviewing code or architecture, identify **specific** unnecessary complexity and propose a simpler alternative. Explain the trade-off; do not label code "overengineered" without evidence. Preserve intentional complexity that pays for an actual requirement or reduces total system complexity.

Prefer evidence from real change scenarios: *How many places must change when this requirement changes? What must a new maintainer understand? How many failure modes or deployment components were added?* These are prompts for judgment, **not numerical scoring rules**.

## Examples of the intended judgment

- **Two similar handlers:** Keep a little duplication if their rules differ or may diverge. Extract only a genuinely shared, stable rule.
- **Three pass-through service layers:** Remove layers that add no policy, isolation, or useful interface.
- **A hypothetical need for many backends:** Implement the backend needed now; don't create a plugin framework without evidence.
- **A database operation that must be atomic:** Use a transaction. Correctness is not overengineering.
- **Security-sensitive cryptography:** Use a proven library instead of writing a "simpler" custom implementation.
- **An irreversible public API or data migration:** Account for known compatibility and migration costs now, even if the implementation is longer.

## Communication

For substantial work, briefly state: **chosen approach**, **why it is the simplest sufficient option**, **complexity deliberately not introduced**, and **verification / residual risks**. For small changes, just explain what changed and how it was checked.

Do not create design documents, comparison tables, scoring systems, new policies, or extra files merely to demonstrate compliance with this skill. The skill itself must not become a source of ceremony.
