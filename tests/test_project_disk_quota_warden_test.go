package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-01"
)

var quotaNow = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

func newWarden(maxProjects int, grace time.Duration) *impl.ProjectDiskQuotaWarden {
	w := impl.NewProjectDiskQuotaWarden(impl.QuotaConfig{MaxProjects: maxProjects, GracePeriod: grace})
	w.SetNow(quotaNow)
	return w
}

func quotaLimits(softBlocks, hardBlocks, softInodes, hardInodes int64) impl.QuotaLimits {
	return impl.QuotaLimits{SoftBlocks: softBlocks, HardBlocks: hardBlocks, SoftInodes: softInodes, HardInodes: hardInodes}
}

func createQuotaProject(t *testing.T, w *impl.ProjectDiskQuotaWarden, projectID string, limits impl.QuotaLimits) {
	t.Helper()
	if err := w.CreateProject(projectID, limits); err != nil {
		t.Fatalf("CreateProject(%q) failed: %v", projectID, err)
	}
}

func reserveQuota(t *testing.T, w *impl.ProjectDiskQuotaWarden, projectID string, blocks, inodes int64) impl.QuotaReservation {
	t.Helper()
	reservation, err := w.Reserve(projectID, blocks, inodes)
	if err != nil {
		t.Fatalf("Reserve(%q, %d, %d) failed: %v", projectID, blocks, inodes, err)
	}
	return reservation
}

func commitQuota(t *testing.T, w *impl.ProjectDiskQuotaWarden, reservationID string) {
	t.Helper()
	if err := w.Commit(reservationID); err != nil {
		t.Fatalf("Commit(%q) failed: %v", reservationID, err)
	}
}

func TestCreateProjectValidatesLimitsAndBound(t *testing.T) {
	w := newWarden(2, time.Hour)
	if err := w.CreateProject(" ", quotaLimits(10, 20, 2, 4)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank project error = %v, want ErrInvalidRequest", err)
	}
	if err := w.CreateProject("p-1", quotaLimits(30, 20, 2, 4)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("soft above hard error = %v, want ErrInvalidRequest", err)
	}
	if err := w.CreateProject("p-1", quotaLimits(10, 0, 2, 4)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero hard limit error = %v, want ErrInvalidRequest", err)
	}
	createQuotaProject(t, w, "p-1", quotaLimits(50, 100, 5, 10))
	if err := w.CreateProject("p-1", quotaLimits(50, 100, 5, 10)); !errors.Is(err, impl.ErrProjectExists) {
		t.Fatalf("duplicate project error = %v, want ErrProjectExists", err)
	}
	createQuotaProject(t, w, "p-2", quotaLimits(50, 100, 5, 10))
	if err := w.CreateProject("p-3", quotaLimits(50, 100, 5, 10)); !errors.Is(err, impl.ErrProjectLimit) {
		t.Fatalf("third project error = %v, want ErrProjectLimit", err)
	}
	project, ok := w.Lookup("p-1")
	if !ok || !project.Active || project.HardBlocks != 100 || project.HardInodes != 10 {
		t.Fatalf("project = %+v/%v, want an active project with the given limits", project, ok)
	}
	if stats := w.Stats(); stats.Projects != 2 || stats.ActiveProjects != 2 {
		t.Fatalf("stats = %+v, want two projects", stats)
	}
}

func TestSetLimitsRejectsHardLimitBelowUsage(t *testing.T) {
	w := newWarden(4, time.Hour)
	if err := w.SetLimits("p-missing", quotaLimits(10, 20, 2, 4)); !errors.Is(err, impl.ErrProjectNotFound) {
		t.Fatalf("unknown project error = %v, want ErrProjectNotFound", err)
	}
	createQuotaProject(t, w, "p-1", quotaLimits(50, 100, 5, 10))
	commitQuota(t, w, reserveQuota(t, w, "p-1", 10, 1).ID)
	if err := w.SetLimits("p-1", quotaLimits(30, 20, 2, 4)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid limits error = %v, want ErrInvalidRequest", err)
	}
	if err := w.SetLimits("p-1", quotaLimits(5, 5, 2, 4)); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("hard limit below usage error = %v, want ErrQuotaExceeded", err)
	}
	project, _ := w.Lookup("p-1")
	if project.HardBlocks != 100 || project.HardInodes != 10 {
		t.Fatalf("limits after rejection = %+v, want the original limits", project)
	}
	if err := w.SetLimits("p-1", quotaLimits(20, 200, 2, 20)); err != nil {
		t.Fatalf("valid limit change failed: %v", err)
	}
	project, _ = w.Lookup("p-1")
	if project.SoftBlocks != 20 || project.HardBlocks != 200 || project.SoftInodes != 2 || project.HardInodes != 20 {
		t.Fatalf("limits after change = %+v, want the new limits", project)
	}
}

func TestReserveThenCommitMovesBothDimensions(t *testing.T) {
	w := newWarden(4, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(50, 100, 5, 10))
	reservation := reserveQuota(t, w, "p-1", 10, 2)
	if reservation.ID == "" || reservation.Status != "pending" || reservation.ProjectID != "p-1" {
		t.Fatalf("reservation = %+v, want a pending reservation", reservation)
	}
	project, _ := w.Lookup("p-1")
	if project.UsedBlocks != 0 || project.UsedInodes != 0 || project.ReservedBlocks != 10 || project.ReservedInodes != 2 {
		t.Fatalf("project after reserve = %+v, want only reserved usage", project)
	}
	commitQuota(t, w, reservation.ID)
	project, _ = w.Lookup("p-1")
	if project.UsedBlocks != 10 || project.UsedInodes != 2 || project.ReservedBlocks != 0 || project.ReservedInodes != 0 {
		t.Fatalf("project after commit = %+v, want committed usage", project)
	}
	if err := w.Commit(reservation.ID); !errors.Is(err, impl.ErrReservationClosed) {
		t.Fatalf("second commit error = %v, want ErrReservationClosed", err)
	}
	if err := w.Cancel(reservation.ID); !errors.Is(err, impl.ErrReservationClosed) {
		t.Fatalf("cancel after commit error = %v, want ErrReservationClosed", err)
	}
	if stats := w.Stats(); stats.Reservations != 0 || stats.UsedBlocks != 10 || stats.UsedInodes != 2 {
		t.Fatalf("stats = %+v, want committed usage without pending reservations", stats)
	}
}

func TestReserveRejectsEitherDimensionAboveHard(t *testing.T) {
	w := newWarden(4, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(10, 10, 5, 5))
	if _, err := w.Reserve("p-1", 11, 0); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("blocks above hard error = %v, want ErrQuotaExceeded", err)
	}
	if _, err := w.Reserve("p-1", 0, 6); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("inodes above hard error = %v, want ErrQuotaExceeded", err)
	}
	if _, err := w.Reserve("p-1", 0, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty reservation error = %v, want ErrInvalidRequest", err)
	}
	reservation := reserveQuota(t, w, "p-1", 5, 5)
	project, _ := w.Lookup("p-1")
	if project.ReservedBlocks != 5 || project.ReservedInodes != 5 {
		t.Fatalf("project = %+v, want the accepted reservation", project)
	}
	if stats := w.Stats(); stats.Reservations != 1 {
		t.Fatalf("reservations = %d, want 1", stats.Reservations)
	}
	if err := w.Commit(reservation.ID); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
}

func TestSoftLimitStartsGraceAndAllowsBeforeExpiry(t *testing.T) {
	w := newWarden(4, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(10, 100, 5, 100))
	reserveQuota(t, w, "p-1", 12, 0)
	project, _ := w.Lookup("p-1")
	if !project.OverSoft || !project.GraceUntil.Equal(quotaNow.Add(time.Hour)) {
		t.Fatalf("project = %+v, want an over-soft project with a one hour grace", project)
	}
	reserveQuota(t, w, "p-1", 1, 0)
	project, _ = w.Lookup("p-1")
	if project.ReservedBlocks != 13 || !project.OverSoft {
		t.Fatalf("project = %+v, want the second reservation inside the grace period", project)
	}
	if stats := w.Stats(); stats.GraceProjects != 1 || stats.Reservations != 2 {
		t.Fatalf("stats = %+v, want one grace project and two reservations", stats)
	}
}

func TestGraceExpiryRejectsFurtherWrites(t *testing.T) {
	w := newWarden(4, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(10, 100, 5, 100))
	reserveQuota(t, w, "p-1", 12, 0)
	w.SetNow(quotaNow.Add(time.Hour + time.Second))
	if _, err := w.Reserve("p-1", 1, 0); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("reservation after grace error = %v, want ErrQuotaExceeded", err)
	}
	project, _ := w.Lookup("p-1")
	if project.ReservedBlocks != 12 {
		t.Fatalf("reserved blocks = %d, want 12", project.ReservedBlocks)
	}
	if stats := w.Stats(); stats.Reservations != 1 {
		t.Fatalf("reservations = %d, want 1", stats.Reservations)
	}
}

func TestFallingBelowSoftLimitClearsGrace(t *testing.T) {
	w := newWarden(4, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(10, 100, 5, 100))
	reservation := reserveQuota(t, w, "p-1", 12, 0)
	project, _ := w.Lookup("p-1")
	if !project.OverSoft {
		t.Fatal("crossing the soft limit did not start a grace window")
	}
	if err := w.Cancel(reservation.ID); err != nil {
		t.Fatalf("Cancel failed: %v", err)
	}
	project, _ = w.Lookup("p-1")
	if project.OverSoft || !project.GraceUntil.IsZero() || project.ReservedBlocks != 0 {
		t.Fatalf("project after cancel = %+v, want no grace and no reservation", project)
	}
	if stats := w.Stats(); stats.GraceProjects != 0 || stats.Reservations != 0 {
		t.Fatalf("stats = %+v, want no grace projects and no reservations", stats)
	}
}

func TestDisableProjectBlocksReservations(t *testing.T) {
	w := newWarden(4, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(50, 100, 5, 10))
	if err := w.DisableProject("p-1"); err != nil {
		t.Fatalf("DisableProject failed: %v", err)
	}
	project, _ := w.Lookup("p-1")
	if project.Active {
		t.Fatal("disabled project reported as active")
	}
	if _, err := w.Reserve("p-1", 1, 0); !errors.Is(err, impl.ErrProjectDisabled) {
		t.Fatalf("reservation on disabled project error = %v, want ErrProjectDisabled", err)
	}
	if err := w.EnableProject("p-1"); err != nil {
		t.Fatalf("EnableProject failed: %v", err)
	}
	reserveQuota(t, w, "p-1", 1, 0)
	if stats := w.Stats(); stats.ActiveProjects != 1 || stats.Reservations != 1 {
		t.Fatalf("stats = %+v, want one active project and one reservation", stats)
	}
}

func TestTransferMovesBothDimensionsAndAudits(t *testing.T) {
	w := newWarden(4, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(50, 100, 5, 10))
	createQuotaProject(t, w, "p-2", quotaLimits(50, 100, 5, 10))
	commitQuota(t, w, reserveQuota(t, w, "p-1", 10, 2).ID)
	if err := w.Transfer("p-1", "p-2", 4, 1); err != nil {
		t.Fatalf("Transfer failed: %v", err)
	}
	from, _ := w.Lookup("p-1")
	to, _ := w.Lookup("p-2")
	if from.UsedBlocks != 6 || from.UsedInodes != 1 || to.UsedBlocks != 4 || to.UsedInodes != 1 {
		t.Fatalf("usage after transfer = %+v/%+v, want 6/1 and 4/1", from, to)
	}
	audit := w.AuditLog()
	if len(audit) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(audit))
	}
	change := audit[0]
	if change.Kind != "transfer" || change.From != "p-1" || change.To != "p-2" || change.Blocks != 4 || change.Inodes != 1 || !change.At.Equal(quotaNow) {
		t.Fatalf("audit entry = %+v, want the transfer record", change)
	}
	if stats := w.Stats(); stats.Audits != 1 || stats.UsedBlocks != 10 || stats.UsedInodes != 2 {
		t.Fatalf("stats = %+v, want one audit and unchanged totals", stats)
	}
}

func TestTransferRejectsInsufficientUsageAndTargetHardLimit(t *testing.T) {
	w := newWarden(4, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(50, 100, 5, 10))
	createQuotaProject(t, w, "p-2", quotaLimits(1, 2, 1, 2))
	commitQuota(t, w, reserveQuota(t, w, "p-1", 3, 1).ID)
	if err := w.Transfer("p-1", "p-2", 4, 0); !errors.Is(err, impl.ErrInsufficientUsage) {
		t.Fatalf("insufficient source error = %v, want ErrInsufficientUsage", err)
	}
	if err := w.Transfer("p-1", "p-2", 3, 0); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("target hard limit error = %v, want ErrQuotaExceeded", err)
	}
	if len(w.AuditLog()) != 0 {
		t.Fatal("failed transfer appended an audit record")
	}
	from, _ := w.Lookup("p-1")
	to, _ := w.Lookup("p-2")
	if from.UsedBlocks != 3 || from.UsedInodes != 1 || to.UsedBlocks != 0 || to.UsedInodes != 0 {
		t.Fatalf("usage after rejected transfers = %+v/%+v, want the original usage", from, to)
	}
}

func TestDeleteProjectRequiresNoUsageOrReservation(t *testing.T) {
	w := newWarden(4, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(50, 100, 5, 10))
	createQuotaProject(t, w, "p-2", quotaLimits(50, 100, 5, 10))
	commitQuota(t, w, reserveQuota(t, w, "p-1", 1, 1).ID)
	if err := w.DeleteProject("p-1"); !errors.Is(err, impl.ErrProjectInUse) {
		t.Fatalf("delete used project error = %v, want ErrProjectInUse", err)
	}
	if _, ok := w.Lookup("p-1"); !ok {
		t.Fatal("used project was removed")
	}
	if err := w.DeleteProject("p-2"); err != nil {
		t.Fatalf("delete empty project failed: %v", err)
	}
	if _, ok := w.Lookup("p-2"); ok {
		t.Fatal("empty project still exists after deletion")
	}
	if stats := w.Stats(); stats.Projects != 1 || stats.UsedBlocks != 1 || stats.UsedInodes != 1 {
		t.Fatalf("stats = %+v, want one project with one block and one inode", stats)
	}
}

func TestConcurrentReserveAndCommitSettlesAtomically(t *testing.T) {
	w := newWarden(4, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(100, 100, 100, 100))
	const workers = 20
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	results := make(chan int64, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reservation, err := w.Reserve("p-1", 10, 1)
			if err != nil {
				errs <- err
				return
			}
			errs <- w.Commit(reservation.ID)
			results <- reservation.Blocks
		}()
	}
	wg.Wait()
	close(errs)
	close(results)
	accepted := 0
	rejected := 0
	for err := range errs {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrQuotaExceeded):
			rejected++
		default:
			t.Fatalf("unexpected reservation error = %v", err)
		}
	}
	blocks := int64(0)
	for amount := range results {
		blocks += amount
	}
	if accepted != 10 || rejected != 10 || blocks != 100 {
		t.Fatalf("accepted/rejected/blocks = %d/%d/%d, want 10/10/100", accepted, rejected, blocks)
	}
	project, _ := w.Lookup("p-1")
	if project.UsedBlocks != 100 || project.UsedInodes != 10 || project.ReservedBlocks != 0 || project.ReservedInodes != 0 {
		t.Fatalf("project = %+v, want 100 blocks and 10 inodes used", project)
	}
	if stats := w.Stats(); stats.Reservations != 0 || stats.GraceProjects != 0 {
		t.Fatalf("stats = %+v, want no pending reservations and no grace", stats)
	}
}

func TestSnapshotRestorePreservesUsageReservationsAndAudit(t *testing.T) {
	w := newWarden(2, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(5, 100, 5, 100))
	createQuotaProject(t, w, "p-2", quotaLimits(50, 100, 5, 10))
	commitQuota(t, w, reserveQuota(t, w, "p-1", 10, 2).ID)
	if err := w.Transfer("p-1", "p-2", 3, 1); err != nil {
		t.Fatalf("Transfer failed: %v", err)
	}
	pending := reserveQuota(t, w, "p-1", 1, 0)
	beforeP1, _ := w.Lookup("p-1")
	beforeP2, _ := w.Lookup("p-2")
	beforeAudit := w.AuditLog()
	beforeStats := w.Stats()
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWarden(2, time.Hour)
	restored.SetNow(quotaNow)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	p1, _ := restored.Lookup("p-1")
	p2, _ := restored.Lookup("p-2")
	if p1 != beforeP1 || p2 != beforeP2 {
		t.Fatalf("restored projects = %+v/%+v, want %+v/%+v", p1, p2, beforeP1, beforeP2)
	}
	audit := restored.AuditLog()
	if len(audit) != len(beforeAudit) || audit[0] != beforeAudit[0] {
		t.Fatalf("restored audit = %+v, want %+v", audit, beforeAudit)
	}
	if stats := restored.Stats(); stats != beforeStats {
		t.Fatalf("restored stats = %+v, want %+v", stats, beforeStats)
	}
	if err := restored.Commit(pending.ID); err != nil {
		t.Fatalf("commit after restore failed: %v", err)
	}
	p1, _ = restored.Lookup("p-1")
	if p1.UsedBlocks != beforeP1.UsedBlocks+1 || p1.ReservedBlocks != 0 {
		t.Fatalf("project after restored commit = %+v, want one more used block", p1)
	}
	restored.SetNow(quotaNow.Add(time.Hour + time.Minute))
	if _, err := restored.Reserve("p-1", 1, 0); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("reservation after restored grace error = %v, want ErrQuotaExceeded", err)
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsState(t *testing.T) {
	w := newWarden(4, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(50, 100, 5, 10))
	commitQuota(t, w, reserveQuota(t, w, "p-1", 2, 1).ID)
	before, _ := w.Lookup("p-1")
	beforeStats := w.Stats()
	if err := w.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	after, ok := w.Lookup("p-1")
	if !ok || after != before {
		t.Fatalf("project after rejected restore = %+v/%v, want %+v", after, ok, before)
	}
	if stats := w.Stats(); stats != beforeStats {
		t.Fatalf("stats after rejected restore = %+v, want %+v", stats, beforeStats)
	}
}

func TestSoftLimitOnInodeDimension(t *testing.T) {
	w := newWarden(4, time.Hour)
	createQuotaProject(t, w, "p-1", quotaLimits(100, 100, 2, 10))
	reserveQuota(t, w, "p-1", 0, 3)
	project, _ := w.Lookup("p-1")
	if !project.OverSoft || !project.GraceUntil.Equal(quotaNow.Add(time.Hour)) || project.ReservedInodes != 3 {
		t.Fatalf("project = %+v, want an inode-driven grace window", project)
	}
	w.SetNow(quotaNow.Add(time.Hour + time.Minute))
	if _, err := w.Reserve("p-1", 0, 1); !errors.Is(err, impl.ErrQuotaExceeded) {
		t.Fatalf("inode reservation after grace error = %v, want ErrQuotaExceeded", err)
	}
	project, _ = w.Lookup("p-1")
	if project.ReservedInodes != 3 {
		t.Fatalf("reserved inodes = %d, want 3", project.ReservedInodes)
	}
}
