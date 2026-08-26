package service
import("context";"errors";"testing";"github.com/11DingKing/cotton-field-response/internal/domain")
func TestAuditWriteFailureIsNotSilentlyAccepted(t *testing.T){f:=newServiceFixture(t);defer f.close();if _,e:=f.store.DB().ExecContext(context.Background(),`CREATE TRIGGER reject_audit BEFORE INSERT ON audit_events BEGIN SELECT RAISE(ABORT,'audit unavailable'); END`);e!=nil{t.Fatal(e)};_,e:=f.service.ListAudit(context.Background(),f.manager,"",20);if e==nil{t.Fatal("audit storage failure was silently accepted")};if !errors.Is(e,domain.ErrNotFound)&&e.Error()==""{t.Fatal(e)}}
