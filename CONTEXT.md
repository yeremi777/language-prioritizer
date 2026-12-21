# Language Prioritizer

Language Prioritizer distributes a learner's available study time across language commitments and schedules eligible activities.

## Language

**User** is the identity a person signs in with. Avoid: account.

**Learner** is the study profile whose goals, availability and history determine a plan.

**Session** is one authenticated sign-in belonging to a user.

**Language** is a language and variant that can be associated with a learner.

**Participation** is a learner's active, paused, exposure-only or native relationship with a language.

**Learning path** is an ordered set of learning nodes a learner follows for one language.

**Learning node** is an entry in a learning path: either a group that organizes other nodes, or an activity.

**Activity** is a study task with a completion state and any prerequisites.

**Prerequisite** is a learning node that must be complete before a dependent node's activities are eligible. A group is complete when all its required, non-archived activities are complete. An archived prerequisite counts as complete.

**Eligible activity** is an activity whose prerequisites are complete, that is not archived, and that is not completed unless it is repeatable.

**Allocation** is the number of study minutes assigned to a language within a planning week.

**Priority rank** is an active language's position in the learner's study order, starting at one for the highest priority.

**Priority score** is the weighted value the planner uses to distribute flexible minutes among active languages.

**Signal** is one of five measured inputs to the priority score: strategic priority, target deficit, milestone urgency, skill gap and neglect.

**Daily target** is the number of actual study minutes required to meet one language’s goal on one learner-local date.

**Planned session** is a scheduled intention to work on an activity.

**Actual study session** is a record of work performed and its actual duration.

**Plan** is a versioned proposal containing allocations, planned sessions and their explanations.

**Availability window** is a dated interval during which a learner can study.

**Draft plan** is a saved plan that the learner has not accepted.

**Published plan** is the accepted plan for one learner and planning week.

**Superseded plan** is a previously accepted plan replaced by another published plan for the same learner and week.

## Relationships

- A **User** owns one **Learner** and can have several **Sessions**.

- A **Learner** has one **Participation** per associated **Language**.
- A **Learner** can have several **Learning paths** per **Language**. A **Participation** selects at most one of them for planning.
- A **Learning path** contains **Learning nodes**. A group can contain groups and activities. An activity contains nothing.
- A **Plan** has one **Allocation** per active language and zero or more **Planned sessions**.
- An **Activity** can have several **Planned sessions**.
- An **Actual study session** may reference a **Planned session**, and may also record unplanned study.

## Confirmed examples

Japanese receives 90 minutes with no eligible activities. Its allocation remains 90 minutes and all 90 minutes are reported as unscheduled.
