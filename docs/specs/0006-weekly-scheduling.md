# Weekly scheduling

## Goal

Turn a successful [weekly allocation](0005-weekly-allocation.md) into planned sessions for one learner and week. For each language, explain where its minutes fit, what the learner can aim to study each day, and how many allocated minutes remain unscheduled.

## Non-goals

Plan preview and persistence, manual overrides, recurring availability, actual study records and activity completion have separate contracts. This milestone specifies the scheduling engine for a newly proposed week. The caller supplies the snapshot and the time from which placement is allowed.

## Acceptance criteria

1. **Snapshot.** Take the learner’s IANA time zone, local Monday week start, evaluation instant, successful allocation rows with scores, the eligible activities of each language’s selected path with their completion state, dated availability, session preferences and policy version. Use the minimum and preferred session durations from the learner profile (both positive whole minutes, minimum ≤ preferred). The optional maximum sessions per local date applies across languages. Omission means unlimited and zero permits no sessions. The optional gap is a nonnegative whole number of elapsed minutes between any two sessions, default zero. Preferred rest weekdays apply to the learner. Preferred study weekdays apply per language. Omitted preference sets are empty. Reject mismatched week or learner, duplicate activity identities, activities that do not belong to their language’s selected path, invalid session durations, weekdays or limits before producing any schedule. A missing selection or an explicitly empty eligible list is a valid outcome for a language.

2. **Availability.** Require an explicit window list. An empty list means the learner has no available time. Each interval is start-inclusive and end-exclusive. Require each interval’s end after its start, as RFC 3339 instants with known offsets matching the zone at those instants. Reject overlap and any interval extending outside the seven local calendar dates. The ending boundary may equal the start of next Monday. Sort by instant, merge touching intervals, clip away time before evaluation, and divide at changes of learner-local date. Round remaining starts inward to the next whole minute and ends inward to the preceding whole minute, retaining already aligned endpoints. Discard empty pieces. Calculate lengths and gaps by elapsed time. A session may cross a clock change within one local date. The two occurrences of a repeated wall time have different offsets. Pin the time-zone rules used for snapshot replay. [RFC 3339, local offsets](https://www.rfc-editor.org/rfc/rfc3339#section-4.2)

3. **Selection.** Process languages by descending unrounded score, then ascending catalogue code in byte order. A learning node has no duration ([ADR 0003](../adr/0003-learning-nodes-have-no-duration.md)), so the language’s allocation is the only quantity that the scheduler divides. Take the eligible list as supplied, in [0003 tree order](0003-learning-paths.md), and do not derive eligibility again. Every session of a language points at the first activity of its list that is not completed, or at the first activity when all are completed. That activity stays open across sessions until the learner completes it. Planning never completes an activity, and planning a prerequisite never unlocks a dependent. An empty list leaves the whole allocation unscheduled.

4. **Placement.** For the current language consider free intervals within one local date. Enforce the daily cap. Remove occupied time plus the configured gap on both sides of every placed session, including across midnight. At the earliest legal minute of each resulting interval, determine whether a session fits under criterion 5. Among fitting candidates prefer a non-rest day, then the date with fewer sessions of this language, then a preferred study weekday, then the earliest instant. Recompute after every placement. Rest days remain available as a fallback. Repeat until the language has no remaining allocation or no candidate fits, then process the next language.

5. **Session length.** Let R be the language’s remaining allocation in minutes, M the minimum duration, P the preferred duration and A the minutes from the candidate’s start to the end of its free interval. The candidate length is C = min(R, P, A). If 0 < R − C < M, a tail shorter than M would remain. When R ≤ A, set C = R, so the session absorbs the tail and exceeds P by less than M. Otherwise reduce C to R − M. Place C only if C ≥ M. This leaves either zero or at least M minutes of allocation. A session exceeds P only by absorbing a tail, and a language never schedules more than its allocation. Session durations use integer minutes even when the weekly allocation uses larger units.

6. **Handoff and explanations.** Return sessions ordered by start instant, with language, activity ID, start, end, duration and learner-local date. Include week, zone, evaluation instant and policy/algorithm versions. For each allocation row in its original saved-rank order, return allocated, scheduled and unscheduled minutes, including rows with zero totals. These must satisfy scheduled + unscheduled = allocated per language. Emit one positive daily target per language/date with sessions, equal to their total minutes. Dates without sessions carry no target. The targets are proposed until publication, when [0004](0004-priority-scoring.md) can use them to measure actual practice.

7. **Partial results.** Retain valid sessions when other work cannot fit. For each positive unscheduled balance emit one warning with that balance and stable reasons. Record NO_ELIGIBLE_ACTIVITY when the eligible list is empty. Otherwise, when placement stops for a language, record BELOW_MINIMUM_SESSION if the balance is below M. If the balance is at least M, search the schedule as it stands at that moment, with its sessions fixed, for one more candidate under criterion 5. Lift the daily cap alone and then the gap alone, and record DAILY_SESSION_LIMIT or MINIMUM_GAP for each lift that lets a candidate fit. If neither does, lift both together and record both reasons when a candidate fits. Otherwise record INSUFFICIENT_AVAILABILITY, including when windows are absent or end before evaluation. Report the limiting value with each reason: the cap, the gap, the minimum or the balance. Sort reasons by code. Multiple causes explain one balance. Never transfer that balance to another language or include it in the allocator’s unallocated balance.

## Decision and trade-off

Use a deterministic greedy order. A first-fit chronological scan could use a rest day despite another open date. A maximum-utilization solver could move a higher-scored language to accommodate lower-scored work. The chosen rule makes each placement reproducible from the visible preferences. It can leave usable capacity idle. For example, with a cap of one session per date, Monday has 40 minutes and Tuesday has 20. A higher-scored language with 20 allocated minutes takes Monday, being the earliest. A lower-scored language with 60 allocated minutes then places only 20 on Tuesday and leaves 40 unscheduled. Giving Tuesday to the first language would have let the second place 40 on Monday. Return the greedy outcome without backtracking.

## Acceptance examples

Unless specified, evaluation precedes the week, minimum duration is 10 minutes, preferred duration is 45, caps, gaps and preferences are empty, and each language has an eligible activity.

| Given | Required outcome |
|---|---|
| Japanese has 90 allocated minutes and no eligible activity. Dutch has 30 allocated minutes and a 30-minute window. | Schedule Dutch for 30. Retain all 90 Japanese minutes as unscheduled with NO_ELIGIBLE_ACTIVITY. Japanese has no daily target. |
| Allocation 50, with 45 minutes free Monday and 15 Tuesday. | Place 40 Monday, which leaves 10 for the minimum, and 10 Tuesday. Daily targets are 40 and 10. With only the Monday window, place 40 and leave 10 unscheduled with INSUFFICIENT_AVAILABILITY. |
| Allocation 60, with adjacent 30-minute windows on one date. | Merge the windows. Place 45 and then 15 back to back, with a 60-minute daily target. Overlapping source windows instead give an input error. |
| One language, allocation 40. Monday is a preferred study day and has 20 minutes. Tuesday has 20. Sunday is a rest day with 20. | Place 20 on Monday and 20 on Tuesday. If Sunday is the only available day, place 20 there and leave 20 unscheduled with INSUFFICIENT_AVAILABILITY. |
| Preferred duration 20, allocation 40, gap 10 and a 50-minute window. | Place 20 at the start and 20 after the gap. A 45-minute window places 20 and 10 and leaves 10 unscheduled with MINIMUM_GAP. With a daily cap of one in the 50-minute window, place 20 and leave 20 with DAILY_SESSION_LIMIT. |
| Japanese ranks above Dutch by score and each has allocation 20. The cap is one session per date. Monday has 30 minutes and Tuesday 20. | Place Japanese on Monday and Dutch on Tuesday. |
| Eligible list: a lesson, then a repeatable revision. A dependent of the lesson is blocked and absent. Allocation and availability are both 60. | Every session points at the lesson. If a completed repeatable revision comes first in the list, every session still points at the lesson. Completion state and prerequisite eligibility stay unchanged. |
| A Monday 23:50–Tuesday 00:20 window, allocation 20, gap 10, one session per date. | Place Monday 23:50–00:00 and Tuesday 00:10–00:20. Each date gets a 10-minute target. |
| Preferred duration 60, allocation 60. New York, 2026-03-08 01:30 −05:00 through 03:30 −04:00. New York, 2026-11-01 01:30 −04:00 through 01:30 −05:00. | Each window fits one 60-minute session. Reject a March start of 02:30 −05:00 because its offset and wall time disagree with the zone at that instant. |
| Allocation 30, single window 09:00–09:30, evaluation at 09:12:20. | Earliest start 09:13. Place 17 minutes, leave 13 unscheduled with INSUFFICIENT_AVAILABILITY, and emit a 17-minute target. |
| Minimum and preferred duration 10, allocation 15, one 60-minute window. | Place one 15-minute session, which absorbs the tail and exceeds the preferred duration by 5. |
| Preferred duration 20, allocation 30, gap 10, cap of one session per date, one 35-minute window. | Place 20 and leave 10 unscheduled with DAILY_SESSION_LIMIT and MINIMUM_GAP, because only lifting both lets a session fit. |
| Allocation 5 and a 60-minute window. | Place nothing. Leave 5 unscheduled with BELOW_MINIMUM_SESSION. |
| Equal scores, one 20-minute window, and an allocation of 20 for each of Dutch and Japanese. | Japanese wins by catalogue code. Reversing the order of input languages or windows preserves the schedule. |

## Verification

At implementation, cover the examples with table-driven Go tests and the existing eligibility contract. Generate bounded snapshots and check containment, session counts, cross-language gaps and daily caps, eligibility, both minute conservation identities (daily targets sum to scheduled minutes per language, and scheduled plus unscheduled equals allocation), and deterministic replay after permuting unordered inputs. Include missing versus empty availability, blank versus explicit zero daily cap, invalid offsets, an empty eligible list, a tail that is absorbed and a tail that reduces a session, a completed repeatable activity first in the list, and an allocation smaller than the minimum. Check each reason code against a search with its constraint lifted. Use an independent minute-by-minute enumeration of legal starts and lengths on small windows to verify each greedy choice against its ordered criteria.

~~~sh
make test
make vet
go test -race ./...
~~~
