package pod

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/cyber5-io/tainer/pkg/tainer/engine"
	"github.com/cyber5-io/tainer/pkg/tainer/manifest"
	"github.com/cyber5-io/tainer/pkg/tainer/progress"
)

// DBExport dumps the pod's database to outPath. Uses mariadb-dump for
// MariaDB pods and pg_dump for Postgres pods (Kompozi or any pod with
// runtime.database=postgres).
func DBExport(ctx context.Context, eng *engine.Client, podName string, m *manifest.Manifest, outPath string) error {
	// db export/import runs only after the pod has started, so the secret
	// already exists — no project dir needed for adoption here.
	secrets, err := LoadOrCreateSecrets(podName, "")
	if err != nil {
		return fmt.Errorf("load secrets for %s: %w", podName, err)
	}
	// The reporter outlives a cancelled ctx: the closing event must land
	// even when the export died of a timeout, or the dashboard's bar runs
	// forever.
	report := progress.Reporter(context.WithoutCancel(ctx), "db-export", podName)
	report("dump", "dumping database", -1, false)
	stopped := func(err error) error {
		report("dump", "the export stopped", 100, true)
		return err
	}
	cmd := dumpCmd(m, secrets)
	res, err := eng.Exec(ctx, ContainerName(podName, RoleDB), cmd)
	if err != nil {
		return stopped(err)
	}
	if res.ExitCode != 0 {
		// Trimmed: this line travels into the dashboard's refusal banner,
		// and a trailing newline would cut the cause out of it.
		return stopped(fmt.Errorf("dump exited %d: %s", res.ExitCode, strings.TrimSpace(string(res.Stderr))))
	}
	if err := os.WriteFile(outPath, res.Stdout, 0644); err != nil {
		return stopped(err)
	}
	report("dump", "database exported", 100, true)
	return nil
}

// DBImport reads a dump from inPath and pipes it into the pod's
// database container's restore command.
func DBImport(ctx context.Context, eng *engine.Client, podName string, m *manifest.Manifest, inPath string) error {
	// db export/import runs only after the pod has started, so the secret
	// already exists — no project dir needed for adoption here.
	secrets, err := LoadOrCreateSecrets(podName, "")
	if err != nil {
		return fmt.Errorf("load secrets for %s: %w", podName, err)
	}
	in, err := os.Open(inPath)
	if err != nil {
		return err
	}
	defer in.Close()
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	report := progress.Reporter(ctx, "db-import", podName)
	report("restore", "restoring database", -1, false)
	cmd := restoreCmd(m, secrets)
	res, err := eng.ExecWithStdin(ctx, ContainerName(podName, RoleDB), cmd, data)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("restore exited %d: %s", res.ExitCode, res.Stderr)
	}
	report("restore", "database imported", 100, true)
	return nil
}

// dumpCmd / restoreCmd use the per-project credentials stored in
// ~/.cyberstack/tainer/secrets/<project>.env (DBUser / DBPassword /
// DBName). The legacy hardcoded "tainer/tainer/<project-name>" predates
// per-project secrets and silently failed auth — process exited before
// the SQL was even written, surfacing as "broken pipe" client-side.
func dumpCmd(m *manifest.Manifest, s *Secrets) []string {
	if m.Runtime.Database == manifest.DatabasePostgres {
		return []string{"pg_dump", "-U", s.DBUser, s.DBName}
	}
	return []string{"mariadb-dump", "-u", s.DBUser, "-p" + s.DBPassword, s.DBName}
}

func restoreCmd(m *manifest.Manifest, s *Secrets) []string {
	if m.Runtime.Database == manifest.DatabasePostgres {
		return []string{"psql", "-U", s.DBUser, s.DBName}
	}
	return []string{"mariadb", "-u", s.DBUser, "-p" + s.DBPassword, s.DBName}
}
