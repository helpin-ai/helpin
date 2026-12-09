# Task board: category columns and swimlanes

This is the working plan for two changes to the Tasks board.

- **Columns** stay workflow states, but you can switch them to **categories**: Backlog, Not started, In progress and Completed. Each category holds every state of that type.
- **Group by** splits the board into horizontal **swimlanes**, using the same options as the list view: Members, Task type, Priority, Severity, Epic and Sprint. The columns are always states or categories; the group is the row divider, as in the list view.

This replaces today's "By members" board, which turns members into the columns. Members become a swimlane option instead.

## What exists today

Checked against `develop` at `b1dda69d8` on 2026-12-09.

| Area | State |
| --- | --- |
| Board modes | `KanbanBoard.tsx` has a Status / Members toggle (`boardDisplayStore.groupBy`, saved per workspace in local storage). Status loads `ListByWorkflowState` (25 tasks per state, then 50 per "load more" through `ListColumnTasks`). Members loads `ListByMember`: one column per member, cards show a state badge, pages through `ListMemberColumnTasks`. |
| Members board queries | `ListByMember` runs one task query per member. A multi-owner task appears in each owner's column. Dragging a card to another member replaces all of its owners with that member (`moveMemberTask`). |
| List grouping | `taskListGrouping.ts` defines None, States, Members, Task type, Priority, Severity, Epic and Sprint. Team field settings hide type, priority, severity, epic and sprint, and an epic or sprint page hides its own option. Grouping happens in the browser over loaded tasks (TanStack Table), with per-state paging only when grouped by state. The choice is component state, so it resets on reload. |
| List group header | `MemoGroupHeaderRow` in `TaskListView.tsx`: chevron, optional state-type icon, label, then task count, total points and completed points with tooltips. Collapsible. |
| State categories | Four state types: `backlog`, `unstarted`, `started`, `done` (`model/pm_workflow.go`). There is no separate cancelled type. |
| CRM category board | `CompanyTasksWorkspace.tsx` already shows tasks in four category columns (`COMPANY_TASK_STATE_GROUPS`: Backlog, Not Started, In Progress, Completed) with state badges on cards. While a card is dragged, each column turns into one drop block per state of that type (`StateDropBlock`, `companyTaskDropStates`). |
| Done column | The ungrouped Done column splits tasks into time groups such as Today and This week (`buildDoneTaskGroups`). |
| Saved views | `PMView` stores filters only, not board layout. |
| Postgres tests | Board repository tests run on SQLite, which accepts SQL that Postgres rejects. That is how the 2026-12-09 member-column error reached production. `.github/workflows/postgres-check.yml` can run Postgres-tagged repository tests. |

## How Jira does it (reference only)

- **Columns:** each column maps one or more statuses. Column colour follows the status category (new, in progress, done). Admins set the mapping per board.
- **Swimlanes:** one method per board: by assignee, epic (parent), project, or saved queries, with a catch-all lane for items that match none. Unassigned items go above or below.
- **What we take:** categories as a built-in column mode (no per-board mapping screen to configure), one swimlane field at a time, a "no value" lane at the bottom, and drop zones per state when a column holds several. The CRM board already has that last one.
- **What we skip:** custom column mappings, query-based lanes and column limits (WIP constraints). They add configuration we don't need yet.

## Behaviour

### Columns: States or Categories

A segmented control in the board's display menu replaces the Status / Members toggle.

- **States** (default): one column per workflow state, as today.
- **Categories:** four columns, Backlog, Not started, In progress and Completed, with the same labels and icons as the CRM board.
  - Each column holds every state of that type, ordered by state position and then task position.
  - Cards show their state badge, as on the members and CRM boards.
  - The header count and points cover all states in the category.
  - **Dragging:** while a card is dragged, each category column shows one drop block per state of that type (the CRM `StateDropBlock`). A category with one state takes the drop directly. A category with no states in this workflow shows "No in-progress states in this workflow" and refuses the drop.
  - Automation bot icons move from column headers to the drop blocks of the automated states.

### Group by: swimlanes

A **Group by** select sits next to the column control. The options are the list view's options without States: **None** (default), Members, Task type, Priority, Severity, Epic and Sprint. The same visibility rules apply, from the shared `getVisibleTaskListGroupOptions`.

- **Header row:** one row of column headers for the whole board, sticky at the top, with each column's total count.
- **Swimlane divider:** each lane starts with a full-width divider styled like the list view's group header (chevron, label, task count, total points, completed points). It is collapsible, and its label stays visible while the board scrolls sideways. Collapsed lanes are saved per workspace.
- **Cells:** below the divider, one cell per column, aligned to the header. A cell shows its first 10 tasks and a "Show more" link that pages that cell only. Empty cells stay as drop targets with a minimum height.
- **Lane order:**
  - Members: alphabetical. Every active member gets a lane when "Show empty groups" is on.
  - Priority and severity: highest first.
  - Task type: feature, bug, chore (the order the task pickers use).
  - Epic: epic position, then name.
  - Sprint: active, then upcoming by start date, then completed.
  - The "No value" lane (Unassigned, No epic, No sprint, No priority) is always last.
- **Multi-owner tasks** appear in each owner's lane, as on today's members board. Lane counts can then add up to more than the column total. Lane tooltips say "includes tasks shared with other members".
- **Done time groups** (Today, This week) appear only on the ungrouped States board. Grouped cells list done tasks flat.
- **Show empty groups** replaces "Show empty columns" when grouped. When ungrouped, "Show empty columns" keeps working as today.

### Dragging between swimlanes

- **Same lane, other column:** changes the state, the same as today.
- **Other lane:** sets the grouped field to that lane's value, and the column still sets the state. One update request carries both changes.
  - Priority, severity, task type, epic, sprint: set to the lane's value. The "No value" lane clears the field.
  - Members: removes the source lane's member and adds the target lane's member, keeping any other owners. Today's members board replaces all owners; see open questions. Dropping on Unassigned removes only the source lane's member.
- **No manual reordering inside a grouped cell.** A cell shows only part of a state, so a position would be ambiguous. Order stays by state and position, as on today's members board.
- **Failures:** if the server rejects a change (permissions, a closed sprint, an epic from another team), the card returns to where it was and a toast explains why. This is the existing optimistic-update pattern.

## Data and API

**Columns only (no group):** no new endpoint.
- Category columns are built in the browser from the existing state columns: the tasks are merged, and counts and points are summed.
- "Load more" in a category loads the next page of each of its states that has more.

**Swimlanes:** one new read endpoint, plus a cell page. They sit next to the existing `/tasks/board/column` and `/tasks/board/members` routes, with the same `pm.read` permission and JSON compression.

```
GET /workspaces/{id}/pm/tasks/board/grid
  ?workflow_id=…&columns=state|state_type&group_by=owner|task_type|priority|severity|epic|sprint
  &per_cell=10&include_empty_groups=true&<existing board filters>

{
  "columns": [{ "key": "<state id or state type>", "label": "…", "state_type": "…", "state_ids": ["…"] }],
  "groups": [{
    "key": "<value or empty>", "label": "…", "member": {…} | null,
    "task_count": 12, "point_total": 30, "completed_points": 8,
    "cells": { "<column key>": { "tasks": [BoardTask…], "task_count": 4, "point_total": 9, "has_more": false } }
  }]
}

GET /workspaces/{id}/pm/tasks/board/grid/cell
  ?workflow_id=…&columns=…&group_by=…&column=<key>&group=<key>&offset=10&limit=50&<filters>
```

- **Two queries, however many lanes:** one aggregate query grouped by (lane key, column key) for counts and points. One task query ranks rows with `ROW_NUMBER() OVER (PARTITION BY lane_key, column_key ORDER BY <board order>)` and keeps the first `per_cell`. This avoids the per-member queries of `ListByMember`.
- **Lane key per field:**
  - Members: `workspace_members.id` through `pm_task_owners`, with a `NULL` key for tasks without owners.
  - Task type, priority, severity: the column value.
  - Epic, sprint: `epic_id`, `sprint_id`.
- **Column key:** `workflow_state_id`, or `pm_workflow_states.state_type` in category mode.
- **Validation:** `columns` and `group_by` are validated against a fixed allowlist in the handler. They choose SQL expressions and are never interpolated.
- **Same rules as today's board:** the endpoint reuses `applyBoardFilters`, `taskSummaryQuery` and `collectAndEnrich`, so filters, omitted rich fields and card data match the current board.
- **Removal:** once the frontend switches, `ListByMember`, `ListMemberColumnTasks`, their handlers, routes and frontend service calls are removed in the same phase, and the unused-code baseline is updated.

## Frontend changes

- `boardDisplayStore`:
  - Replace `groupBy: 'status' | 'members'` with `columns: 'state' | 'state_type'` and `swimlanes` (a `TaskListGroupByOption` other than `workflow_state`), plus `collapsedLanes`.
  - A stored `'members'` value migrates to `columns: 'state'` and `swimlanes: 'owner'`, so people who used the members board land on its nearest equivalent.
- Move `COMPANY_TASK_STATE_GROUPS` and `StateDropBlock` out of `components/crm` into a shared PM module, so CRM and the Tasks board use one set of labels and one drop block.
- **New `BoardSwimlanes` component:** sticky header row, lane dividers (reusing the list group header's parts), cells reusing `TaskCard` and the existing dnd-kit setup.
  - Lanes are virtualized vertically with `@tanstack/react-virtual`, which the list already uses.
  - It replaces the member-column rendering in `KanbanBoard.tsx`.
- `pmBoardStore`: grid state, cell paging and the move action (state plus grouped field) replace `memberColumns`, `loadMemberBoard`, `loadMoreMemberColumn` and `moveMemberTask`. Real-time task events refetch the grid, as they refresh the board today.
- Follow the Quiet Hairline guide (`.agents/skills/helpin-design-system`): hairline dividers, no extra containers around lanes, shared option selection for the Group by select, and a check in light and dark mode.

## Phases

1. **Category columns.**
   - Frontend only, on the existing endpoints.
   - Includes the columns control, the shared state groups and drop blocks, merged paging and the board settings migration.
   - The Members toggle stays until phase 2.
2. **Swimlanes.**
   - The grid and cell endpoints, the Group by select and `BoardSwimlanes`.
   - Cross-lane drags, collapsed lanes, and removing the members board and its endpoints.
3. **Later, separate plan.**
   - Save columns and group-by in saved views.
   - Keep the list view's group-by across reloads.
   - More group-by fields: team, labels (multi-value, like members) and due-date buckets.

## Tests

- **Repository, SQLite:** aggregates and per-cell limits for every group-by field. Multi-owner tasks counted once per owner. The "No value" lane. Category columns spanning several states. Filters applied to both queries.
- **Repository, Postgres:** the grid and cell queries run in the `postgres-check` workflow. Window functions and `DISTINCT`/`ORDER BY` combinations must be checked on Postgres. The member-column bug passed SQLite and failed only on Postgres.
- **Handler:** unknown `columns` or `group_by` values return 400. Permission checks match the current board routes.
- **Frontend unit tests:**
  - Settings migration from `'members'`.
  - Category merge and paging.
  - Lane order per field.
  - The cross-lane move payload, including the owner swap that keeps other owners.
  - Rollback on a failed move.
- **Browser (Playwright, mocked API):**
  - Switch columns and group-by.
  - Collapse a lane and reload.
  - Drag a card across a lane and a column.
  - Drop into a category with two states.

## Open questions

1. **Owner swaps.** Dragging a multi-owner task between member lanes: swap only that member (recommended) or replace all owners as today?
2. **Category labels.** Keep the CRM labels (Backlog, Not started, In progress, Completed) for both boards (recommended), or rename both together?
3. **Lane limit.** Should very large workspaces cap the number of member lanes shown, or is virtualization enough? I'd start without a cap and measure.
