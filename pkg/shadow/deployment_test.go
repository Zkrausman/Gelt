package shadow

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeployment_ServiceBehavior(t *testing.T) {
	// Read the systemd service file
	serviceFile := filepath.Join("..", "..", "deploy", "gelt-shadow.service")
	content, err := os.ReadFile(serviceFile)
	if err != nil {
		t.Fatalf("Failed to read service file: %v", err)
	}

	svcStr := string(content)
	if !strings.Contains(svcStr, "ExecStart=/opt/gelt/bin/linux/gelt shadow daemon") {
		t.Errorf("Service file missing expected ExecStart line")
	}
	if !strings.Contains(svcStr, "Environment=\"GELT_AUTO_SPAWN_ORCHESTRATOR=false\"") {
		t.Errorf("Service file missing GELT_AUTO_SPAWN_ORCHESTRATOR override")
	}
}

func TestDeployment_SetupScript_Validation(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	repoRoot := filepath.Join(wd, "..", "..")
	scriptPath := filepath.Join(repoRoot, "deploy", "setup-vm.sh")

	tmpDir := t.TempDir()

	optDir := filepath.Join(tmpDir, "opt")
	homeDir := filepath.Join(tmpDir, "home")
	systemdDir := filepath.Join(tmpDir, "systemd")

	if err := os.MkdirAll(optDir, 0700); err != nil {
		t.Fatalf("create opt fixture directory: %v", err)
	}
	if err := os.MkdirAll(homeDir, 0700); err != nil {
		t.Fatalf("create home fixture directory: %v", err)
	}
	if err := os.MkdirAll(systemdDir, 0700); err != nil {
		t.Fatalf("create systemd fixture directory: %v", err)
	}

	// Create mock binary source
	binDir := filepath.Join(tmpDir, "bin", "linux")
	if err := os.MkdirAll(binDir, 0700); err != nil {
		t.Fatalf("create binary fixture directory: %v", err)
	}
	mockBin := filepath.Join(binDir, "gelt")
	if err := os.WriteFile(mockBin, []byte("mockbinary"), 0600); err != nil {
		t.Fatalf("write mock binary: %v", err)
	}

	// Read the real service template into the repo mock so sed works properly
	realSvcPath := filepath.Join(repoRoot, "deploy", "gelt-shadow.service")
	realSvcData, err := os.ReadFile(realSvcPath)
	if err != nil {
		t.Fatalf("Failed to read real service template for mock: %v", err)
	}
	deployDir := filepath.Join(tmpDir, "deploy")
	if err := os.MkdirAll(deployDir, 0700); err != nil {
		t.Fatalf("create deploy fixture directory: %v", err)
	}
	// #nosec G703 -- deployDir is created below t.TempDir above.
	if err := os.WriteFile(filepath.Join(deployDir, "gelt-shadow.service"), realSvcData, 0600); err != nil {
		t.Fatalf("write mock service template: %v", err)
	}

	// Mock binaries for the script to prevent permission denied errors
	mockBinDir := filepath.Join(tmpDir, "mockbin")
	if err := os.MkdirAll(mockBinDir, 0700); err != nil {
		t.Fatalf("create mock bin directory: %v", err)
	}

	createMock := func(name string) {
		p := filepath.Join(mockBinDir, name)
		if err := os.WriteFile(p, []byte("#!/bin/bash\nexit 0\n"), 0600); err != nil {
			t.Fatalf("write mock %s command: %v", name, err)
		}
		// #nosec G302 -- mock commands must be executable for PATH lookup and remain inside owner-private t.TempDir.
		if err := os.Chmod(p, 0700); err != nil {
			t.Fatalf("make mock %s command executable: %v", name, err)
		}
	}
	createMock("useradd")
	createMock("chown")
	createMock("systemctl")
	createMock("su")
	createMock("id")

	pStat := filepath.Join(mockBinDir, "stat")
	if err := os.WriteFile(pStat, []byte("#!/bin/bash\necho \"gelt:gelt\"\n"), 0600); err != nil {
		t.Fatalf("write initial mock stat command: %v", err)
	}
	// #nosec G302 -- stat must be executable for PATH lookup and remains inside owner-private t.TempDir.
	if err := os.Chmod(pStat, 0700); err != nil {
		t.Fatalf("make initial mock stat command executable: %v", err)
	}

	env := os.Environ()
	pathIdx := -1
	for i, e := range env {
		if strings.HasPrefix(e, "PATH=") {
			pathIdx = i
			break
		}
	}
	newPath := "PATH=" + mockBinDir
	if pathIdx != -1 {
		newPath += ":" + strings.TrimPrefix(env[pathIdx], "PATH=")
	}

	// Prepare custom env
	scriptEnv := append(os.Environ(),
		newPath,
		"GELT_OPT_DIR="+filepath.ToSlash(optDir),
		"GELT_HOME_DIR="+filepath.ToSlash(homeDir),
		"SYSTEMD_DIR="+filepath.ToSlash(systemdDir),
	)

	// Function to explicitly check if bash considers a file executable
	isBashExecutable := func(path string) bool {
		err := exec.Command("bash", "-c", "[ -x '"+path+"' ]").Run()
		return err == nil
	}

	setupExecutableFixture := func() string {
		mockBinSlash := filepath.ToSlash(mockBin)
		// Explicit shebang is required on Windows Git Bash for files without .exe to be considered executable
		err := exec.Command("bash", "-c", "echo '#!/bin/bash' > '"+mockBinSlash+"' && echo 'mockbinary' >> '"+mockBinSlash+"' && chmod +x '"+mockBinSlash+"'").Run()
		if err != nil {
			t.Fatalf("Failed to create and chmod +x mockBin via bash: %v", err)
		}

		if !isBashExecutable(mockBinSlash) {
			t.Skip("Shell execution bit cannot be reliably represented on this Windows runner")
		}

		mockBinData, err := os.ReadFile(mockBin)
		if err != nil {
			t.Fatalf("Failed to read mock binary for hashing: %v", err)
		}
		hashBytes := sha256.Sum256(mockBinData)
		return hex.EncodeToString(hashBytes[:])
	}

	setupNonExecutableFixture := func() string {
		mockBinSlash := filepath.ToSlash(mockBin)
		err := exec.Command("bash", "-c", "echo '#!/bin/bash' > '"+mockBinSlash+"' && echo 'mockbinary' >> '"+mockBinSlash+"' && chmod -x '"+mockBinSlash+"'").Run()
		if err != nil {
			t.Fatalf("Failed to create and chmod -x mockBin via bash: %v", err)
		}

		if isBashExecutable(mockBinSlash) {
			t.Skip("Shell execution bit cannot be reliably represented on this Windows runner")
		}

		mockBinData, err := os.ReadFile(mockBin)
		if err != nil {
			t.Fatalf("Failed to read mock binary for hashing: %v", err)
		}
		hashBytes := sha256.Sum256(mockBinData)
		return hex.EncodeToString(hashBytes[:])
	}

	// Test 1: Missing source artifact
	if err := os.Remove(mockBin); err != nil {
		t.Fatalf("remove source fixture for missing-binary case: %v", err)
	}
	cmd := exec.Command("bash", scriptPath, "0000000000000000000000000000000000000000000000000000000000000000")
	cmd.Dir = tmpDir
	cmd.Env = scriptEnv
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("Expected failure with missing binary, but got success")
	}
	if !strings.Contains(string(out), "Error: Binary bin/linux/gelt not found") {
		t.Fatalf("Expected missing binary error, got: %s", string(out))
	}

	// Test 2: Non-executable source artifact
	realHash := setupNonExecutableFixture()
	cmd = exec.Command("bash", scriptPath, realHash)
	cmd.Dir = tmpDir
	cmd.Env = scriptEnv
	out, err = cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("Expected failure with non-executable binary, but got success")
	}
	if !strings.Contains(string(out), "Error: Source binary bin/linux/gelt is not executable") {
		t.Fatalf("Expected non-executable binary error, got: %s", string(out))
	}

	// Test 3: No arguments (missing SHA)
	setupExecutableFixture()
	cmd = exec.Command("bash", scriptPath)
	cmd.Dir = tmpDir
	cmd.Env = scriptEnv
	out, err = cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("Expected failure with no SHA provided, but got success")
	}
	if !strings.Contains(string(out), "Error: A valid 64-character hex SHA-256 must be provided") {
		t.Fatalf("Expected missing SHA error, got: %s", string(out))
	}

	// Test 4: Malformed SHA
	setupExecutableFixture()
	cmd = exec.Command("bash", scriptPath, "invalid-sha")
	cmd.Dir = tmpDir
	cmd.Env = scriptEnv
	out, err = cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("Expected failure with malformed SHA provided, but got success")
	}
	if !strings.Contains(string(out), "Error: A valid 64-character hex SHA-256 must be provided") {
		t.Fatalf("Expected malformed SHA error, got: %s", string(out))
	}

	// Test 5: Mismatched SHA (valid hex but wrong hash)
	setupExecutableFixture()
	cmd = exec.Command("bash", scriptPath, "0000000000000000000000000000000000000000000000000000000000000000")
	cmd.Dir = tmpDir
	cmd.Env = scriptEnv
	out, err = cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("Expected failure with mismatched SHA provided, but got success")
	}
	if !strings.Contains(string(out), "Error: SHA-256 mismatch") {
		t.Fatalf("Expected mismatched SHA error, got: %s", string(out))
	}

	// Test 6: Incorrect ownership
	realHash = setupExecutableFixture()
	if err := os.WriteFile(pStat, []byte("#!/bin/bash\necho \"root:root\"\n"), 0600); err != nil {
		t.Fatalf("write incorrect-owner stat command: %v", err)
	}
	// #nosec G302 -- stat must be executable for PATH lookup and remains inside owner-private t.TempDir.
	if err := os.Chmod(pStat, 0700); err != nil {
		t.Fatalf("make incorrect-owner stat command executable: %v", err)
	}
	cmd = exec.Command("bash", scriptPath, realHash)
	cmd.Dir = tmpDir
	cmd.Env = scriptEnv
	out, err = cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("Expected failure with incorrect ownership, but got success")
	}
	if !strings.Contains(string(out), "Error: Incorrect ownership") {
		t.Fatalf("Expected incorrect ownership error, got: %s", string(out))
	}

	// Restore ownership mock to success
	if err := os.WriteFile(pStat, []byte("#!/bin/bash\necho \"gelt:gelt\"\n"), 0600); err != nil {
		t.Fatalf("restore mock stat command: %v", err)
	}
	// #nosec G302 -- stat must be executable for PATH lookup and remains inside owner-private t.TempDir.
	if err := os.Chmod(pStat, 0700); err != nil {
		t.Fatalf("restore mock stat command executable bit: %v", err)
	}

	// Test 7: Successful Hash matching (lowercase)
	realHash = setupExecutableFixture()
	cmd = exec.Command("bash", scriptPath, realHash)
	cmd.Dir = tmpDir
	cmd.Env = scriptEnv
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Expected success with valid SHA, but got failure: %v\nOutput: %s", err, string(out))
	}

	// Test 8: Successful Hash matching (uppercase)
	realHash = setupExecutableFixture()
	upperHash := strings.ToUpper(realHash)
	cmd = exec.Command("bash", scriptPath, upperHash)
	cmd.Dir = tmpDir
	cmd.Env = scriptEnv
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Expected success with valid uppercase SHA, but got failure: %v\nOutput: %s", err, string(out))
	}

	// Verify that the rendered service file accurately uses GELT_OPT_DIR
	renderedSvcPath := filepath.Join(systemdDir, "gelt-shadow.service")
	renderedSvcData, err := os.ReadFile(renderedSvcPath)
	if err != nil {
		t.Fatalf("Failed to read rendered service file: %v", err)
	}
	renderedSvcStr := string(renderedSvcData)

	expectedExecStart := "ExecStart=" + filepath.ToSlash(optDir) + "/bin/linux/gelt shadow daemon"
	if !strings.Contains(renderedSvcStr, expectedExecStart) {
		t.Errorf("Rendered service file missing expected ExecStart. Expected to contain: %s", expectedExecStart)
	}

	expectedWorkDir := "WorkingDirectory=" + filepath.ToSlash(optDir)
	if !strings.Contains(renderedSvcStr, expectedWorkDir) {
		t.Errorf("Rendered service file missing expected WorkingDirectory. Expected to contain: %s", expectedWorkDir)
	}

	// Test 9: Regression for sed unsafety (metacharacters in path)
	realHash = setupExecutableFixture()
	optDirUnsafe := filepath.Join(tmpDir, "tmp", "gelt&a")
	scriptEnvUnsafe := append(os.Environ(),
		newPath,
		"GELT_OPT_DIR="+filepath.ToSlash(optDirUnsafe),
		"GELT_HOME_DIR="+filepath.ToSlash(homeDir),
		"SYSTEMD_DIR="+filepath.ToSlash(systemdDir),
	)

	// Create required mock directories for the script
	if err := os.MkdirAll(filepath.Join(optDirUnsafe, "bin", "linux"), 0700); err != nil {
		t.Fatalf("create unsafe-path fixture directory: %v", err)
	}

	cmd = exec.Command("bash", scriptPath, realHash)
	cmd.Dir = tmpDir
	cmd.Env = scriptEnvUnsafe
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Expected success with unsafe opt dir containing metacharacters, but got failure: %v\nOutput: %s", err, string(out))
	}

	renderedSvcDataUnsafe, err := os.ReadFile(renderedSvcPath)
	if err != nil {
		t.Fatalf("Failed to read rendered service file for unsafe path test: %v", err)
	}
	renderedSvcStrUnsafe := string(renderedSvcDataUnsafe)

	expectedExecStartUnsafe := "ExecStart=" + filepath.ToSlash(optDirUnsafe) + "/bin/linux/gelt shadow daemon"
	if !strings.Contains(renderedSvcStrUnsafe, expectedExecStartUnsafe) {
		t.Errorf("Rendered service file with unsafe path missing expected ExecStart. Expected to contain: %s", expectedExecStartUnsafe)
	}
}
