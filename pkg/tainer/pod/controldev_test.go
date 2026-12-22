package pod

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cyber5-io/tainer/pkg/tainer/config"
	"github.com/cyber5-io/tainer/pkg/tainer/controldev"
	"github.com/cyber5-io/tainer/pkg/tainer/manifest"
	"github.com/cyber5-io/tainer/pkg/tainer/registry"
	"github.com/docker/docker/api/types/container"
)

// devProject is a checkout of the dashboard: an ordinary nodejs project,
// optionally carrying the control-dev marker.
func devProject(marked bool) *manifest.Manifest {
	return &manifest.Manifest{
		Version: 1,
		Project: manifest.ProjectConfig{Name: "control-dev", Type: manifest.TypeNodeJS, Domain: "devmy.tainer.me", ControlDev: marked},
		Runtime: manifest.RuntimeConfig{Node: "22", Database: manifest.DatabaseNone},
	}
}

func devHome(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("TAINER_SMOKE_IMAGES", "")
	t.Setenv("TAINER_LEGACY_IMAGES", "")
	t.Setenv("TAINER_IMAGE_REPO", "")
	return t.TempDir()
}

func envHas(env []string, prefix string) bool {
	return slices.ContainsFunc(env, func(e string) bool { return strings.HasPrefix(e, prefix) })
}

func assertNoAccess(t *testing.T, m *manifest.Manifest, dir string) {
	t.Helper()
	if hasControlAccess(m, dir) {
		t.Error("hasControlAccess = true, want false")
	}
	if got, want := ImageRefIn(m, RoleApp, dir), "ghcr.io/cyber5-io/tainer-nodejs-app:node-22"; got != want {
		t.Errorf("app image = %q, want %q", got, want)
	}
	mounts, env := gatewayInjection(m, RoleApp, "/home/u/.cyberstack", dir)
	if len(mounts) != 0 || len(env) != 0 {
		t.Errorf("gateway injection = %+v %v, want none", mounts, env)
	}
	if s := controlAccessStamp(m, dir, RoleApp); s != "" {
		t.Errorf("stamp = %q, want empty", s)
	}
}

func TestMarkerWithoutApprovalGrantsNothing(t *testing.T) {
	dir := devHome(t)
	assertNoAccess(t, devProject(true), dir)
}

func TestApprovalWithoutMarkerGrantsNothing(t *testing.T) {
	dir := devHome(t)
	if err := controldev.Allow(dir); err != nil {
		t.Fatal(err)
	}
	assertNoAccess(t, devProject(false), dir)
}

func TestMarkerPlusApprovalGrantsControlAccess(t *testing.T) {
	dir := devHome(t)
	if err := controldev.Allow(dir); err != nil {
		t.Fatal(err)
	}
	m := devProject(true)
	if !hasControlAccess(m, dir) {
		t.Fatal("marked + approved must have control access")
	}
	if got, want := ImageRefIn(m, RoleApp, dir), "ghcr.io/cyber5-io/tainer-control-app:node-22"; got != want {
		t.Errorf("app image = %q, want %q (the runtime base, not the sealed image)", got, want)
	}
	if got := ImageRefIn(m, RoleWeb, dir); got != "ghcr.io/cyber5-io/tainer-caddy-web:2-alpine" {
		t.Errorf("web image changed: %q", got)
	}
	mounts, env := gatewayInjection(m, RoleApp, "/home/u/.cyberstack", dir)
	if len(mounts) != 1 || mounts[0].Source != "/home/u/.cyberstack/control" || !mounts[0].ReadOnly {
		t.Errorf("gateway mounts = %+v", mounts)
	}
	for _, want := range []string{"TAINER_CONTROL_TOKEN_FILE=", "TAINER_GATEWAY_ADDR_FILE=", "TAINER_PROJECT_PATH=" + dir} {
		if !envHas(env, want) {
			t.Errorf("env missing %q: %v", want, env)
		}
	}
	if !slices.Contains(env, "TAINER_CONTROL_DEV=1") {
		t.Errorf("an approved dev copy must know it is one: %v", env)
	}
	if envHas(env, "TAINER_CONTROL_DEV_ACCESS=") {
		t.Errorf("the dev-access count is gone: %v", env)
	}
	if m, e := gatewayInjection(m, RoleWeb, "/home/u/.cyberstack", dir); len(m) != 0 || len(e) != 0 {
		t.Errorf("web role must get nothing: %+v %v", m, e)
	}
	// Still source-mounted like any nodejs project.
	found := false
	appMounts, err := buildMounts(m, dir, RoleApp)
	if err != nil {
		t.Fatal(err)
	}
	realProj, _ := filepath.EvalSymlinks(dir)
	for _, mt := range appMounts {
		if mt.Source == realProj && mt.Target == "/var/www" {
			found = true
		}
	}
	if !found {
		t.Errorf("marked project must keep the whole-project mount: %+v", appMounts)
	}
	if s := controlAccessStamp(m, dir, RoleApp); s == "" {
		t.Error("approved app container must carry an access stamp")
	}
	if s := controlAccessStamp(m, dir, RoleWeb); s != "" {
		t.Errorf("web stamp = %q, want empty", s)
	}
}

func TestApprovalIsPathSpecific(t *testing.T) {
	dir := devHome(t)
	other := t.TempDir()
	if err := controldev.Allow(other); err != nil {
		t.Fatal(err)
	}
	assertNoAccess(t, devProject(true), dir)
}

func TestImageRefUsesTheRegisteredFolder(t *testing.T) {
	dir := devHome(t)
	m := devProject(true)
	if err := registry.Add(m.Project.Name, dir, string(m.Project.Type), m.Project.Domain); err != nil {
		t.Fatal(err)
	}
	if got := ImageRef(m, RoleApp); got != "ghcr.io/cyber5-io/tainer-nodejs-app:node-22" {
		t.Errorf("unapproved: %q", got)
	}
	if err := controldev.Allow(dir); err != nil {
		t.Fatal(err)
	}
	if got := ImageRef(m, RoleApp); got != "ghcr.io/cyber5-io/tainer-control-app:node-22" {
		t.Errorf("approved: %q", got)
	}
}

func TestControlPodIgnoresDevApprovals(t *testing.T) {
	devHome(t)
	ctl := controlManifest(t)
	dir := config.ControlDir()
	check := func(when string) {
		t.Helper()
		_, env := gatewayInjection(ctl, RoleApp, "/home/u/.cyberstack", dir)
		if envHas(env, "TAINER_CONTROL_DEV") {
			t.Errorf("%s: the built-in dashboard is not a dev copy and gets no dev env: %v", when, env)
		}
		if s := controlAccessStamp(ctl, dir, RoleApp); s != "" {
			t.Errorf("%s: stamp = %q, want empty", when, s)
		}
	}
	check("no approvals")
	for _, d := range []string{t.TempDir(), t.TempDir()} {
		if err := controldev.Allow(d); err != nil {
			t.Fatal(err)
		}
	}
	check("two approvals")
	if got := ImageRefIn(ctl, RoleApp, dir); got != "ghcr.io/cyber5-io/tainer-control:1.0.13" {
		t.Errorf("pinned control pod keeps the sealed image, got %q", got)
	}
}

func TestIsApprovedControlDev(t *testing.T) {
	dir := devHome(t)
	if IsApprovedControlDev(devProject(true), dir) {
		t.Error("marked but unapproved must not count")
	}
	if err := controldev.Allow(dir); err != nil {
		t.Fatal(err)
	}
	if !IsApprovedControlDev(devProject(true), dir) {
		t.Error("marked and approved must count")
	}
	if IsApprovedControlDev(devProject(false), dir) {
		t.Error("approved folder without the marker must not count")
	}
	ctl := controlManifest(t)
	if IsApprovedControlDev(ctl, config.ControlDir()) {
		t.Error("the built-in control pod is not a dev copy")
	}
}

func inspWithStamp(stamp string, running bool) container.InspectResponse {
	labels := map[string]string{}
	if stamp != "" {
		labels[LabelControlAccess] = stamp
	}
	return container.InspectResponse{
		ContainerJSONBase: &container.ContainerJSONBase{State: &container.State{Running: running}},
		Config:            &container.Config{Labels: labels},
	}
}

func TestAccessIsRecheckedOnEveryStart(t *testing.T) {
	cases := []struct {
		have, want string
		recreate   bool
	}{
		{"", "", false},
		{"granted", "granted", false},
		{"granted", "", true}, // revoked: drop the token
		{"", "granted", true}, // newly approved
	}
	for _, c := range cases {
		for _, running := range []bool{true, false} {
			if got := accessChanged(inspWithStamp(c.have, running), c.want); got != c.recreate {
				t.Errorf("have %q want %q running=%v: recreate=%v, want %v", c.have, c.want, running, got, c.recreate)
			}
		}
	}
}

func TestEnsureLeavesARunningControlAppAloneWhenApprovalsChange(t *testing.T) {
	dir := controlTestHome(t)
	f := newFakeControl()
	mf := filepath.Join(dir, "tainer.yaml")
	f.running(RoleWeb, mf, [2]string{filepath.Join(dir, "data"), "/var/www/data"})
	f.running(RoleApp, mf, [2]string{filepath.Join(dir, "data"), "/var/www/data"})
	if err := controldev.Allow(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := ensureControlPod(context.Background(), f.ops()); err != nil {
		t.Fatal(err)
	}
	if len(f.starts) != 0 || len(f.removed) != 0 {
		t.Errorf("an approval elsewhere must not touch the control pod: starts=%d removed=%v", len(f.starts), f.removed)
	}
}

func devContainer(manifestPath, stamp string, running bool) container.InspectResponse {
	insp := inspWithStamp(stamp, running)
	insp.Config.Labels[LabelManifestPath] = manifestPath
	return insp
}

func writeDevManifest(t *testing.T, dir string) string {
	t.Helper()
	mf := filepath.Join(dir, "tainer.yaml")
	writeFile(t, mf, "version: 1\nproject:\n  name: control-dev\n  type: nodejs\n  domain: devmy.tainer.me\n  control-dev: true\nruntime:\n  node: \"22\"\n  database: none\n")
	return mf
}

func TestRevokeRecreatesARunningDevPodWithoutTheToken(t *testing.T) {
	dir := devHome(t)
	mf := writeDevManifest(t, dir)
	f := newFakeControl()
	f.containers[ContainerName("control-dev", RoleWeb)] = devContainer(mf, "", true)
	f.containers[ContainerName("control-dev", RoleApp)] = devContainer(mf, "granted", true)
	// Not approved (revoked): the token-holding app container must go first.
	if err := reconcileControlAccess(context.Background(), f.ops(), mf, dir); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.removed, []string{ContainerName("control-dev", RoleApp)}) {
		t.Errorf("removed = %v, want the app container", f.removed)
	}
	if len(f.starts) != 1 || f.starts[0].ProjectDir != dir {
		t.Errorf("running pod must be started again: %+v", f.starts)
	}
}

func TestRevokeOfAStoppedDevPodRemovesTheTokenOnly(t *testing.T) {
	dir := devHome(t)
	mf := writeDevManifest(t, dir)
	f := newFakeControl()
	f.containers[ContainerName("control-dev", RoleWeb)] = devContainer(mf, "", false)
	f.containers[ContainerName("control-dev", RoleApp)] = devContainer(mf, "granted", false)
	if err := reconcileControlAccess(context.Background(), f.ops(), mf, dir); err != nil {
		t.Fatal(err)
	}
	if len(f.removed) != 1 || len(f.starts) != 0 {
		t.Errorf("stopped pod: removed=%v starts=%d, want app removed and no start", f.removed, len(f.starts))
	}
}

func TestRevokeFailsClosedWhenTheRestartFails(t *testing.T) {
	dir := devHome(t)
	mf := writeDevManifest(t, dir)
	f := newFakeControl()
	f.startErr = context.DeadlineExceeded
	f.containers[ContainerName("control-dev", RoleWeb)] = devContainer(mf, "", true)
	f.containers[ContainerName("control-dev", RoleApp)] = devContainer(mf, "granted", true)
	if err := reconcileControlAccess(context.Background(), f.ops(), mf, dir); err == nil {
		t.Fatal("a failed restart must be reported")
	}
	if _, ok := f.containers[ContainerName("control-dev", RoleApp)]; ok {
		t.Error("the token-holding container must be gone even when the restart fails")
	}
}

func TestReconcileLeavesMatchingAndForeignPodsAlone(t *testing.T) {
	dir := devHome(t)
	mf := writeDevManifest(t, dir)
	f := newFakeControl()
	f.containers[ContainerName("control-dev", RoleApp)] = devContainer(mf, "", true)
	if err := reconcileControlAccess(context.Background(), f.ops(), mf, dir); err != nil {
		t.Fatal(err)
	}
	// Same name, created from another folder: not this checkout's pod.
	f.containers[ContainerName("control-dev", RoleApp)] = devContainer("/elsewhere/tainer.yaml", "granted", true)
	if err := reconcileControlAccess(context.Background(), f.ops(), mf, dir); err != nil {
		t.Fatal(err)
	}
	if len(f.removed) != 0 || len(f.starts) != 0 {
		t.Errorf("removed=%v starts=%d, want nothing", f.removed, len(f.starts))
	}
}

func TestAllowRecreatesARunningDevPodWithAccess(t *testing.T) {
	dir := devHome(t)
	mf := writeDevManifest(t, dir)
	if err := controldev.Allow(dir); err != nil {
		t.Fatal(err)
	}
	f := newFakeControl()
	f.containers[ContainerName("control-dev", RoleWeb)] = devContainer(mf, "", true)
	f.containers[ContainerName("control-dev", RoleApp)] = devContainer(mf, "", true)
	if err := reconcileControlAccess(context.Background(), f.ops(), mf, dir); err != nil {
		t.Fatal(err)
	}
	if len(f.removed) != 1 || len(f.starts) != 1 {
		t.Errorf("removed=%v starts=%d, want the app recreated", f.removed, len(f.starts))
	}
}

func TestDevContainersDoNotRestartThemselves(t *testing.T) {
	dir := devHome(t)
	if err := controldev.Allow(dir); err != nil {
		t.Fatal(err)
	}
	dev := resolveControlAccess(devProject(true), dir)
	if got := restartPolicyFor(dev, RoleApp); got != "no" {
		t.Errorf("approved checkout app: %q, want no (the runtime must not bring it back unchecked)", got)
	}
	if got := restartPolicyFor(dev, RoleWeb); got != "unless-stopped" {
		t.Errorf("approved checkout web: %q", got)
	}
	ctl := resolveControlAccess(controlManifest(t), config.ControlDir())
	if got := restartPolicyFor(ctl, RoleApp); got != "unless-stopped" {
		t.Errorf("control pod app: %q, want unless-stopped", got)
	}
	plain := resolveControlAccess(devProject(false), dir)
	if got := restartPolicyFor(plain, RoleApp); got != "unless-stopped" {
		t.Errorf("plain project: %q", got)
	}
}

func TestDevAccessNeedsNodejs(t *testing.T) {
	dir := devHome(t)
	if err := controldev.Allow(dir); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []manifest.ProjectType{manifest.TypeWordPress, manifest.TypePHP, manifest.TypeNextJS} {
		m := devProject(true)
		m.Project.Type = typ
		m.Runtime.PHP = "8.3"
		if hasControlAccess(m, dir) {
			t.Errorf("%s: an approved, marked folder of another type must get nothing", typ)
		}
		if mounts, env := gatewayInjection(m, RoleApp, "/home/u/.cyberstack", dir); len(mounts)+len(env) != 0 {
			t.Errorf("%s: gateway injection %+v %v", typ, mounts, env)
		}
	}
}

func TestControlNamedElsewhereIsNotPinned(t *testing.T) {
	dir := devHome(t)
	m := controlManifest(t)
	m.Project.ControlDev = true
	if err := controldev.Allow(dir); err != nil { // even hand-approved
		t.Fatal(err)
	}
	if hasControlAccess(m, dir) {
		t.Fatal("a project named control outside the built-in folder must get no control access")
	}
	if got := ImageRefIn(m, RoleApp, dir); got != "ghcr.io/cyber5-io/tainer-nodejs-app:node-22" {
		t.Errorf("image = %q, want the plain nodejs image", got)
	}
	if mounts, env := gatewayInjection(m, RoleApp, "/home/u/.cyberstack", dir); len(mounts)+len(env) != 0 {
		t.Errorf("gateway injection %+v %v", mounts, env)
	}
	if err := checkControlName(m, dir); err == nil || !strings.Contains(err.Error(), "rename") {
		t.Errorf("start must refuse it with a rename hint, got %v", err)
	}
}

func TestBuiltInControlPodIsStillPinned(t *testing.T) {
	devHome(t)
	m := controlManifest(t)
	dir := config.ControlDir()
	if !hasControlAccess(m, dir) || checkControlName(m, dir) != nil {
		t.Fatal("the built-in control pod must keep its access")
	}
	if got := ImageRefIn(m, RoleApp, dir); got != "ghcr.io/cyber5-io/tainer-control:1.0.13" {
		t.Errorf("image = %q", got)
	}
	if got := ImageRef(m, RoleApp); got != "ghcr.io/cyber5-io/tainer-control:1.0.13" {
		t.Errorf("ImageRef = %q", got)
	}
	if checkControlName(devProject(true), dir) != nil {
		t.Error("other names are never refused")
	}
}

// grantedDev registers a restored, token-holding dev app container in f.
func grantedDev(f *fakeControl, project, manifestPath string) string {
	name := ContainerName(project, RoleApp)
	insp := devContainer(manifestPath, "granted", true)
	insp.Config.Labels[LabelPod] = project
	insp.Config.Labels[LabelRole] = RoleApp
	f.containers[name] = insp
	return name
}

func TestBootEnsureRemovesARestoredRevokedDevContainer(t *testing.T) {
	controlTestHome(t)
	dir := t.TempDir()
	mf := writeDevManifest(t, dir)
	f := newFakeControl()
	name := grantedDev(f, "control-dev", mf) // approval revoked while tainer was down
	if err := ensureControlPod(context.Background(), f.ops()); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.removed, name) {
		t.Errorf("removed = %v, want %s", f.removed, name)
	}
}

func TestBootEnsureRemovesDevContainersOfGoneOrUnmarkedFolders(t *testing.T) {
	controlTestHome(t)
	f := newFakeControl()
	gone := grantedDev(f, "gone", filepath.Join(t.TempDir(), "missing", "tainer.yaml"))
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "tainer.yaml"), "version: 1\nproject:\n  name: unmarked\n  type: nodejs\n  domain: x.tainer.me\nruntime:\n  node: \"22\"\n  database: none\n")
	if err := controldev.Allow(dir); err != nil {
		t.Fatal(err)
	}
	unmarked := grantedDev(f, "unmarked", filepath.Join(dir, "tainer.yaml"))
	if err := ensureControlPod(context.Background(), f.ops()); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{gone, unmarked} {
		if !slices.Contains(f.removed, n) {
			t.Errorf("%s not removed: %v", n, f.removed)
		}
	}
}

func TestBootEnsureKeepsAnApprovedDevContainer(t *testing.T) {
	controlTestHome(t)
	dir := t.TempDir()
	mf := writeDevManifest(t, dir)
	if err := controldev.Allow(dir); err != nil {
		t.Fatal(err)
	}
	f := newFakeControl()
	name := grantedDev(f, "control-dev", mf)
	if err := ensureControlPod(context.Background(), f.ops()); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(f.removed, name) {
		t.Errorf("approved dev container removed: %v", f.removed)
	}
}
