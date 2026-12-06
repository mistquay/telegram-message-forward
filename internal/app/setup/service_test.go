package setup

import (
	"context"
	"errors"
	"testing"

	appauth "telegram-message-forward/internal/app/auth"
)

const testCode = "ABCD-EFGH-JKMN"

type fakeEnv struct {
	inspection Inspection
	inspectErr error
	gotDSN     string
	gotKey     string
	written    bool
	writeDSN   string
	writeKey   string
}

func newTestService(env *fakeEnv, opts Options) *Service {
	opts.SetupCode = testCode
	opts.ConfigPath = "data/config.yaml"
	opts.NeedsSetup = true
	if opts.DSNSource == "" {
		opts.DSNSource = SourceNone
	}
	if opts.KeySource == "" {
		opts.KeySource = SourceNone
	}
	opts.Inspect = func(_ context.Context, dsn, key string) (Inspection, error) {
		env.gotDSN, env.gotKey = dsn, key
		return env.inspection, env.inspectErr
	}
	opts.Write = func(_, dsn, key string) error {
		env.written, env.writeDSN, env.writeKey = true, dsn, key
		return nil
	}
	opts.NewKey = func() (string, error) { return "generated-key-0123456789abcdef01", nil }
	return NewService(opts)
}

func TestConfigureRejectsWrongSetupCode(t *testing.T) {
	env := &fakeEnv{}
	svc := newTestService(env, Options{})
	err := svc.Configure(context.Background(), Input{SetupCode: "WRONG", DSN: "postgres://u:p@h/db", ClientIP: "1.2.3.4"})
	if !errors.Is(err, ErrSetupCode) || env.gotDSN != "" {
		t.Fatalf("err = %v, inspected = %q", err, env.gotDSN)
	}
	for range 10 {
		_ = svc.Configure(context.Background(), Input{SetupCode: "WRONG", ClientIP: "1.2.3.4"})
	}
	var limited appauth.ErrTooManyAttempts
	if err := svc.Configure(context.Background(), Input{SetupCode: testCode, ClientIP: "1.2.3.4"}); !errors.As(err, &limited) {
		t.Fatalf("repeated failures should be rate limited, got %v", err)
	}
}

func TestConfigureEmptyDatabaseGeneratesKey(t *testing.T) {
	env := &fakeEnv{}
	svc := newTestService(env, Options{})
	err := svc.Configure(context.Background(), Input{SetupCode: " abcd-efgh-jkmn ", DSN: "postgres://u:p@h:5432/db"})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if !env.written || env.writeDSN != "postgres://u:p@h:5432/db" || env.writeKey != "generated-key-0123456789abcdef01" {
		t.Fatalf("unexpected write: %+v", env)
	}
	select {
	case <-svc.Configured():
	default:
		t.Fatal("Configured should be closed")
	}
	if st := svc.Status(); st.NeedsSetup || st.Phase != PhaseStarting {
		t.Fatalf("status = %+v", st)
	}
	if err := svc.Configure(context.Background(), Input{SetupCode: testCode, DSN: "postgres://u:p@h/db"}); !errors.Is(err, ErrAlreadyConfigured) {
		t.Fatalf("second configure err = %v", err)
	}
}

func TestConfigureExistingDatabaseRequiresOriginalKey(t *testing.T) {
	env := &fakeEnv{inspection: Inspection{Initialized: true, HasCiphertext: true}}
	svc := newTestService(env, Options{})
	err := svc.Configure(context.Background(), Input{SetupCode: testCode, DSN: "postgres://u:p@h/db"})
	if !errors.Is(err, ErrKeyRequired) || env.written {
		t.Fatalf("err = %v, written = %v", err, env.written)
	}

	env.inspectErr = ErrKeyMismatch
	err = svc.Configure(context.Background(), Input{SetupCode: testCode, DSN: "postgres://u:p@h/db", EncryptionKey: "ffffffffffffffffffffffffffffffff"})
	if !errors.Is(err, ErrKeyMismatch) || env.written {
		t.Fatalf("mismatch err = %v, written = %v", err, env.written)
	}

	env.inspectErr = nil
	key := "0123456789abcdef0123456789abcdef"
	if err := svc.Configure(context.Background(), Input{SetupCode: testCode, DSN: "postgres://u:p@h/db", EncryptionKey: key}); err != nil {
		t.Fatalf("Configure with original key: %v", err)
	}
	if env.gotKey != key || env.writeKey != key {
		t.Fatalf("original key should be verified and written: %+v", env)
	}
}

func TestConfigureUsesEnvDSNAndDoesNotWriteIt(t *testing.T) {
	env := &fakeEnv{}
	svc := newTestService(env, Options{DSN: "postgres://env:p@envhost/db", DSNSource: SourceEnv})
	if st := svc.Status(); st.DatabaseSource != SourceEnv {
		t.Fatalf("status = %+v", st)
	}
	err := svc.Configure(context.Background(), Input{SetupCode: testCode, DSN: "postgres://ignored@other/db"})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if env.gotDSN != "postgres://env:p@envhost/db" {
		t.Fatalf("env dsn should be used, inspected %q", env.gotDSN)
	}
	if env.writeDSN != "" || env.writeKey == "" {
		t.Fatalf("only the generated key should be written: %+v", env)
	}
}

func TestConfigureValidatesInput(t *testing.T) {
	env := &fakeEnv{}
	svc := newTestService(env, Options{})
	for _, dsn := range []string{"", "mysql://u:p@h/db", "postgres://tmf:CHANGE_ME@h/db", "not a dsn"} {
		if err := svc.Configure(context.Background(), Input{SetupCode: testCode, DSN: dsn}); !errors.Is(err, ErrInvalidDSN) {
			t.Fatalf("dsn %q err = %v", dsn, err)
		}
	}
	if err := svc.Configure(context.Background(), Input{SetupCode: testCode, DSN: "host=db user=u dbname=tmf", EncryptionKey: "short"}); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("short key err = %v", err)
	}
	env.inspectErr = errors.New("connection refused")
	var dbErr DatabaseError
	if err := svc.Configure(context.Background(), Input{SetupCode: testCode, DSN: "host=db user=u dbname=tmf"}); !errors.As(err, &dbErr) {
		t.Fatalf("db err = %v", err)
	}
}

func TestStatusOnlyModeRejectsSubmissions(t *testing.T) {
	svc := NewService(Options{NeedsSetup: false, DSNSource: SourceFile, KeySource: SourceFile})
	svc.MarkStartFailed()
	if st := svc.Status(); st.NeedsSetup || st.Phase != PhaseStartFailed {
		t.Fatalf("status = %+v", st)
	}
	if err := svc.Configure(context.Background(), Input{SetupCode: "", DSN: "postgres://u@h/db"}); !errors.Is(err, ErrSetupCode) {
		t.Fatalf("status-only mode should reject, got %v", err)
	}
}

func TestConfigureInitializedDatabaseWithoutCiphertextGeneratesKey(t *testing.T) {
	// 已建表但没有任何密文（例如向导第一步后数据卷丢失）：不能卡死，应生成新密钥。
	env := &fakeEnv{inspection: Inspection{Initialized: true}}
	svc := newTestService(env, Options{})
	if err := svc.Configure(context.Background(), Input{SetupCode: testCode, DSN: "postgres://u:p@h/db"}); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if env.writeKey != "generated-key-0123456789abcdef01" {
		t.Fatalf("expected generated key, got %+v", env)
	}
}
