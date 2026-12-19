package main

import (
	"debug/elf"
	"slices"
	"strings"
	"testing"
)

func TestLinuxGLIBCRequirementsIncludeAllVersionDependencies(t *testing.T) {
	versions := linuxGLIBCRequirements([]elf.DynamicVersionNeed{
		{Name: "libc.so.6", Needs: []elf.DynamicVersionDep{{Dep: "GLIBC_2.28"}}},
		{Name: "libpthread.so.0", Needs: []elf.DynamicVersionDep{{Dep: "GLIBC_2.28"}, {Dep: "GLIBC_2.30", Flags: elf.VER_FLG_WEAK}}},
		{Name: "libstdc++.so.6", Needs: []elf.DynamicVersionDep{{Dep: "GLIBCXX_3.4"}}},
	})
	if !slices.Equal(versions, []string{"GLIBC_2.28", "GLIBC_2.30"}) || verifyLinuxGLIBC("goim-rd", versions) == nil {
		t.Fatalf("incomplete GLIBC version check: %v", versions)
	}
}

func TestVerifyLinuxDynamicRequirementsAllowsPureGoVivaBaseline(t *testing.T) {
	if err := verifyLinuxDynamicRequirements(
		"GoIM",
		[]string{"libc.so.6", "libdl.so.2", "libpthread.so.0"},
		[]string{"GLIBC_2.2.5", "GLIBC_2.3.4"},
	); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyLinuxDynamicRequirementsRejectsNewGLIBC(t *testing.T) {
	err := verifyLinuxDynamicRequirements("GoIM", []string{"libc.so.6"}, []string{"GLIBC_2.28", "GLIBC_2.29", "GLIBC_2.30"})
	if err == nil || strings.Contains(err.Error(), "GLIBC_2.28") || !strings.Contains(err.Error(), "GLIBC_2.29") || !strings.Contains(err.Error(), "GLIBC_2.30") {
		t.Fatalf("new GLIBC requirements error = %v", err)
	}
}

func TestVerifyLinuxDynamicRequirementsRejectsUnexpectedLibraries(t *testing.T) {
	err := verifyLinuxDynamicRequirements("GoIM", []string{"libc.so.6", "libgtk-3.so.0"}, nil)
	if err == nil || !strings.Contains(err.Error(), "libgtk-3.so.0") {
		t.Fatalf("unexpected library error = %v", err)
	}
}
