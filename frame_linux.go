package main

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// Linux fb.h prefixes. The physical addresses are unsigned long (pointer sized).
type fixedInfo struct {
	ID                        [16]byte
	Start                     uintptr
	Length, Type, Aux, Visual uint32
	XPan, YPan, YWrap, Pad    uint16
	Stride                    uint32
	Rest                      [128]byte
}
type variableInfo struct {
	X, Y, VirtualX, VirtualY, OffsetX, OffsetY, Bits, Gray uint32
	R, G, B                                                field
	Rest                                                   [192]byte
}

func openScreen(path string) (*screen, error) {
	f, e := os.OpenFile(path, os.O_RDWR, 0)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	var v variableInfo
	var info fixedInfo
	if _, _, err := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), 0x4600, uintptr(unsafe.Pointer(&v))); err != 0 {
		return nil, err
	}
	if _, _, err := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), 0x4602, uintptr(unsafe.Pointer(&info))); err != 0 {
		return nil, err
	}
	if v.X != 480 || v.Y != 320 || v.Gray != 0 || (v.Bits != 16 && v.Bits != 32) || info.Visual != 2 || info.Type != 0 {
		return nil, errors.New("expected a landscape 480x320 true-color 16/32-bit framebuffer")
	}
	for _, ch := range []field{v.R, v.G, v.B} {
		if ch.Reverse != 0 || ch.Bits < 1 || ch.Bits > 8 || ch.Offset+ch.Bits > v.Bits {
			return nil, errors.New("unsupported framebuffer channels")
		}
	}
	s := &screen{stride: int(info.Stride), bpp: int(v.Bits / 8), red: v.R, green: v.G, blue: v.B}
	s.offset = int(v.OffsetY)*s.stride + int(v.OffsetX)*s.bpp
	if s.stride < 480*s.bpp || s.offset+319*s.stride+480*s.bpp > int(info.Length) {
		return nil, errors.New("invalid framebuffer geometry")
	}
	s.memory, e = syscall.Mmap(int(f.Fd()), 0, int(info.Length), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if e != nil {
		return nil, e
	}
	return s, nil
}
