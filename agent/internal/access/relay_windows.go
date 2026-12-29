package access

import (
	"encoding/binary"
	"net/netip"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// fromInside looks up which program opened the connection. One that Windows
// doesn't list, such as from WSL with mirrored networking, isn't from here.
func fromInside(peer, local netip.AddrPort) bool {
	pid, ok := owner(peer, local)
	if !ok {
		return true
	}
	name, ok := programOf(pid)
	return !ok || isRelay(name)
}

// owner returns the process whose end of the connection is peer.
func owner(peer, local netip.AddrPort) (uint32, bool) {
	if peer.Addr().Is4() {
		if pid, ok := inTable(windows.AF_INET, peer, local); ok {
			return pid, true
		}
	}
	return inTable(windows.AF_INET6, peer, local)
}

func inTable(family uint32, peer, local netip.AddrPort) (uint32, bool) {
	const connections = 4 // TCP_TABLE_OWNER_PID_CONNECTIONS
	size := uint32(64 << 10)
	var b []byte
	for range 5 { // it may grow in between
		b = make([]byte, size)
		r, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(family), connections, 0) //nolint:gosec // as Windows asks for
		if r == 0 {
			return find(b, family == windows.AF_INET6, peer, local)
		}
		if windows.Errno(r) != windows.ERROR_INSUFFICIENT_BUFFER {
			return 0, false
		}
		size += 4 << 10
	}
	return 0, false
}

// find reads a MIB_TCPTABLE_OWNER_PID, or its form for IPv6.
func find(b []byte, six bool, peer, local netip.AddrPort) (uint32, bool) {
	row, near, nearPort, far, farPort, pid, length := 24, 4, 8, 12, 16, 20, 4
	if six {
		row, near, nearPort, far, farPort, pid, length = 56, 0, 20, 24, 44, 52, 16
	}
	end := func(r []byte, at, port int) netip.AddrPort {
		a, _ := netip.AddrFromSlice(r[at : at+length])
		return netip.AddrPortFrom(a.Unmap(), binary.BigEndian.Uint16(r[port:]))
	}
	n := int(binary.LittleEndian.Uint32(b))
	for b = b[4:]; n > 0 && len(b) >= row; n, b = n-1, b[row:] {
		if end(b, near, nearPort) == peer && end(b, far, farPort) == local {
			return binary.LittleEndian.Uint32(b[pid:]), true
		}
	}
	return 0, false
}

// programOf returns the file name of a process. The list of all has it also for
// those that the agent may not open.
func programOf(pid uint32) (string, bool) {
	all, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return "", false
	}
	defer func() { _ = windows.CloseHandle(all) }()
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(all, &e); err == nil; err = windows.Process32Next(all, &e) {
		if e.ProcessID == pid {
			return windows.UTF16ToString(e.ExeFile[:]), true
		}
	}
	return "", false
}
