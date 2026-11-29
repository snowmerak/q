# Task: Prevent resuming superseded turns via SubmitTurn replay, ResolveApproval, or ResolveQuestion

## 1. Objective
- Enforce the single-latest-turn resumption invariant across all remaining entrypoints (`SubmitTurn` idempotent replay of orphan/failed/cancelled turns, `ResolveApproval`, and `ResolveQuestion`) so a superseded historical turn can never resume against newer user messages.
- Add focused regression tests covering all three superseded-turn resume paths.

## 2. Target Files (Strict Scope)
Only modify these files (plus write `docs/handoff/result.md`):
- `pkg/runtime/engine.go`
- `pkg/runtime/tools_loop.go`
- `pkg/runtime/runtime_test.go`
- `pkg/runtime/tools_test.go`

## 3. Specs & Constraints
1. **`pkg/runtime/engine.go`**:
   - Add unexported helper:
     ```go
     func ensureLatestTurnTx(ctx context.Context, tx storage.RDBTx, roomID, turnID string, sentinel error) error {
     	latest, err := tx.Turns().ListByRoom(ctx, roomID, 1)
     	if err != nil {
     		return err
     	}
     	if len(latest) > 0 && latest[0].ID != turnID {
     		return fmt.Errorf("%w: only the latest turn in a room can be resumed", sentinel)
     	}
     	return nil
     }
     ```
   - In `SubmitTurn`, inside `if !wasCreated`:
     - In `case domain.TurnStatusRunning:` (after checking `if e.hub.IsTurnActive(roomID, t.ID) { return nil }`): call `if err := ensureLatestTurnTx(ctx, tx, roomID, turn.ID, ErrTurnNotRetryable); err != nil { return err }` BEFORE calling `fenceInterruptedToolsTx` or `e.hub.StartTurn`.
     - In `default:` (failed/cancelled): call `if err := ensureLatestTurnTx(ctx, tx, roomID, turn.ID, ErrTurnNotRetryable); err != nil { return err }` BEFORE calling `e.hub.StartTurn`.
   - In `RetryTurn`, inside `e.rdb.Tx`: call `if err := ensureLatestTurnTx(ctx, tx, roomID, turn.ID, ErrTurnNotRetryable); err != nil { return err }` instead of duplicating the `ListByRoom(ctx, roomID, 1)` logic.

2. **`pkg/runtime/tools_loop.go`**:
   - In `ResolveApproval` inside `e.rdb.Tx`: call `if err := ensureLatestTurnTx(ctx, tx, roomID, turn.ID, ErrNotAwaiting); err != nil { return err }` before `tx.Tools().UpdateInvocation` and `tx.Turns().Update`.
   - In `ResolveQuestion` inside `e.rdb.Tx`: call `if err := ensureLatestTurnTx(ctx, tx, roomID, turn.ID, ErrNotAwaiting); err != nil { return err }` before `tx.Tools().UpdateQuestion` and `tx.Turns().Update`.

3. **Regression Tests**:
   - `pkg/runtime/runtime_test.go`: Extend `TestRetryTurnRejectsSupersededTurn` (or add `TestSubmitTurnRejectsSupersededRequestIDResume`) verifying that after Turn 1 fails (also test orphan `TurnStatusRunning`) and Turn 2 completes in the same room, resending Turn 1's `RequestID` and text via `eng.SubmitTurn` returns `errors.Is(err, runtime.ErrTurnNotRetryable)`, triggers zero extra LLM calls, and appends zero new messages under Turn 1.
   - `pkg/runtime/tools_test.go`: Add `TestResolveApprovalAndQuestionRejectSupersededTurn`:
     - Subtest `approval`: Turn 1 triggers a `request_approval` tool call and pauses with `TurnStatusAwaitingApproval` and a `pending_approval` invocation (`inv1`). Submit Turn 2 in the same room and let Turn 2 complete. Call `eng.ResolveApproval(ctx, roomID, inv1.ID, "approve", "")` and assert it returns `errors.Is(err, runtime.ErrNotAwaiting)`, triggers zero extra LLM calls, appends zero new messages under Turn 1, and leaves `inv1.Status == domain.ToolStatusPendingApproval`.
     - Subtest `question`: Turn 1 triggers `ask_to_user` and pauses with `TurnStatusAwaitingUser` and a `pending` question (`q1`). Submit Turn 2 in the same room and let Turn 2 complete. Call `eng.ResolveQuestion(ctx, roomID, q1.ID, "answer")` and assert it returns `errors.Is(err, runtime.ErrNotAwaiting)`, triggers zero extra LLM calls, appends zero new messages under Turn 1, and leaves `q1.Status == domain.QuestionStatusPending`.

4. **General Rules**:
   - No unrelated refactoring. Do NOT run `git commit` or `git push`.
   - Windows `windows/arm64`: do NOT use `-race` in `go test`.

## 4. Verification
Must pass (without `-race`):
- `go vet ./...`
- `go test -count=1 ./pkg/runtime/... ./pkg/app/... ./pkg/storage/... ./pkg/memory/...`

## 5. Reporting (`docs/handoff/result.md`)
- Max 3 bullets summarizing changes, verification Pass/Fail, and any blockers.
