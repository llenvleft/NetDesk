package main

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"net"
	"time"
)

// RFC 1350 octet uploads. A short block ends the transfer, including an
// empty block for exact multiples of 512. Acknowledge success after commit.
func (s *localService) receiveTFTP(c *net.UDPConn, addr *net.UDPAddr, rel string) {
	fail := func(err error) {
		code, msg := byte(3), "Write failed"
		if errors.Is(err, fs.ErrExist) {
			code, msg = 6, "File already exists"
		} else if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrInvalid) {
			code, msg = 2, "Access denied"
		}
		c.Write(append(append([]byte{0, 5, 0, code}, msg...), 0))
		s.observe(addr.String(), "上传失败", 0)
	}
	u, err := s.beginUpload(rel)
	if err != nil {
		fail(err)
		return
	}
	defer u.close()
	var data [517]byte
	ack := []byte{0, 4, 0, 0}
	start := time.Now()
	for block := 1; block <= 65535; block++ {
		n := 0
		for retry := 0; retry < 5; retry++ {
			if time.Since(start) > 5*time.Minute || !s.canWrite() {
				fail(fs.ErrPermission)
				return
			}
			c.SetDeadline(time.Now().Add(2 * time.Second))
			if _, err = c.Write(ack); err != nil {
				return
			}
			n, err = c.Read(data[:])
			if err != nil {
				continue
			}
			if n < 4 || n > 516 || binary.BigEndian.Uint16(data[:2]) != 3 {
				return
			}
			if int(binary.BigEndian.Uint16(data[2:4])) == block {
				break
			}
			n = 0 // acknowledge the preceding block again without writing it twice
		}
		if err != nil || n == 0 {
			s.observe(addr.String(), "上传超时", 0)
			return
		}
		if block == 65535 && n == 516 {
			fail(errFileLimit)
			return
		}
		if _, err = u.file.Write(data[4:n]); err != nil {
			fail(err)
			return
		}
		binary.BigEndian.PutUint16(ack[2:], uint16(block))
		if n == 516 {
			continue
		}
		if err = u.commit(); err != nil {
			fail(err)
			return
		}
		c.SetDeadline(time.Now().Add(2 * time.Second))
		c.Write(ack)
		s.observe(addr.String(), "已上传", 0)
		s.log(addr.IP.String() + " · 已上传 " + rel)
		// Retry the final ACK if the client retransmits its last datagram.
		if k, e := c.Read(data[:]); e == nil && k == n && binary.BigEndian.Uint16(data[:2]) == 3 && int(binary.BigEndian.Uint16(data[2:4])) == block {
			c.Write(ack)
		}
		return
	}
}
