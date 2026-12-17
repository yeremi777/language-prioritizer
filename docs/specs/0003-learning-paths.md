# Learning paths

## Goal

A signed-in learner can author learning paths of groups and activities with prerequisites, select one path per language for planning, complete activities, and list the eligible activities of a language.

## Non-goals

A resource catalogue, skill evidence, goals and milestones, priority scoring and scheduling are excluded. Learning nodes and paths are never hard-deleted. The auth, profile, participation cap and rank behavior of [0002-learner-inputs](0002-learner-inputs.md) keep their behavior; participation only gains the selected path.

## Acceptance criteria

### Paths and selection

- AC-1: `POST /api/v1/learning-paths` with `language_code`, `title` and optional `description` returns 201 with the path. The authenticated learner must have a participation in that language, in any mode, or the request returns 422. `GET /api/v1/learning-paths` lists the learner's paths by language code then title, filtered by `?language_code=` when given. `GET` and `PATCH /api/v1/learning-paths/{id}` read and change `title`, `description` and `archived`.
- AC-2: `PATCH /api/v1/learner/languages/{code}` accepts `learning_path_id`, and participations return it. The path must belong to the learner, match the participation's language and not be archived, or the request returns 422. `null` clears the selection. Archiving a selected path returns 409 `PATH_SELECTED` and changes nothing.

### Nodes

- AC-3: `POST /api/v1/learning-paths/{id}/nodes` returns 201 with the node. `node_type` is one of the groups `course`, `phase`, `level`, `module`, `unit` or the activities `lesson`, `exercise`, `revision`, `assessment`, `practical_task`. An activity requires `estimated_minutes` greater than zero, and a group rejects it. `parent_id` must name a group in the same path. `position` defaults to one after the last sibling. Activities accept `source_title`, `source_url`, `notes`, `skill_tags` from `grammar`, `vocabulary`, `listening`, `speaking`, `pronunciation`, `reading`, `writing`, `conversation`, and the flags `optional`, `repeatable` and `splittable`. `repeatable` defaults to true for `revision` and `assessment` and false otherwise, and `splittable` defaults to false. Invalid input returns 422 with `details.fields`.
- AC-4: `GET /api/v1/learning-nodes/{id}` returns the node with `parent_id`, `prerequisite_ids`, `completed_at` and `eligible`. `PATCH /api/v1/learning-nodes/{id}` changes any field of AC-3 plus `archived`, re-validated after the change. `node_type` changes only within its kind. A move under the node itself or its descendant returns 422.
- AC-5: `GET /api/v1/learning-paths/{id}/nodes` returns every node of the path in tree order: siblings by position then creation, each group followed by its descendants.

### Prerequisites

- AC-6: `POST /api/v1/learning-nodes/{id}/prerequisites` with `prerequisite_id` adds the edge and returns the node. Adding an existing edge changes nothing. A self edge or an edge to another path returns 422. `DELETE /api/v1/learning-nodes/{id}/prerequisites/{prerequisite_id}` removes the edge and returns 204.
- AC-7: An edge or a move that makes a dependency impossible to satisfy returns 409 `PREREQUISITE_CYCLE` and changes nothing. This covers direct and indirect cycles, a group requiring its own descendant or ancestor, and cycles formed through group edges.
- AC-8: Concurrent edge insertions on one path from separate connections never leave a cycle.

### Completion and eligibility

- AC-9: `PUT /api/v1/learning-nodes/{id}/completion` sets `completed_at` on an activity and returns the node. `DELETE` clears it. Both are idempotent, and either on a group returns 422. Completing an activity never completes another node.
- AC-10: An activity is eligible when it is not archived and has no archived ancestor, it is not completed unless repeatable, and every prerequisite of the activity and of each of its ancestors is complete. A prerequisite activity is complete when completed or archived. A prerequisite group is complete when each of its activities that is neither optional nor archived is complete, and an archived group counts as complete. Optional activities can be eligible.
- AC-11: `GET /api/v1/learner/languages/{code}/eligible-activities` returns the eligible activities of the participation's selected path in tree order, and an empty list when no path is selected. Parallel branches are eligible together, and completing a prerequisite makes its dependents eligible.

### Isolation and contract

- AC-12: Every path, node, prerequisite and completion route acts only on the authenticated learner's paths. Another learner's path or node returns 404.
- AC-13: OpenAPI documents every new route under the tags `learning-paths` and `learning-nodes`, with requests, responses and errors, and the route/contract and tag tests pass.

## Verification

```sh
make test
make test-integration
make vet
go build ./...
go test -race ./...
```

Demo: with a registered learner who has Japanese as an active language, create a path with a unit of two lessons and a revision, make the second lesson require the first, select the path, list eligible activities, complete the first lesson, and list them again to see the second lesson appear.

## Decisions so far

- A learner can keep several learning paths per language, and the participation selects the one planning uses. This follows PRD §12's selected active learning path.
- Prerequisites can link activities and groups, so "Unit 2 needs Unit 1" is one edge. A group as dependent blocks every activity under it.
- An archived prerequisite counts as complete, because archiving removes a node from the learner's path and should not block later work.
- Group types and activity types follow the PRD node list. Only activities carry work, completion and source details.
- Skill tags are the eight PRD skill dimensions, so later skill-gap scoring compares like with like. Jyutping and Pinyin practice are pronunciation.
- Revision and assessment default to repeatable because PRD §12 keeps them available after completion.
- Sibling positions allow gaps and are never renumbered.
- Cycle checks run on a graph of start and completion events of every node, so hierarchy, group edges and activity edges are checked together under a lock on the path row, as [0000-init](0000-init.md) states.
- Archiving a selected path is rejected rather than clearing the selection silently.
- The path, node and prerequisite tables belong to the init migration. The development database is reset before applying it, as in [0001-accounts](0001-accounts.md).
- Node positions start at 1, like priority ranks. Siblings with equal positions are ordered by creation time, then by ID.
- Path and node writes lock the path row, and path archiving also locks the learner row, so edge edits and path selection are serialized.
