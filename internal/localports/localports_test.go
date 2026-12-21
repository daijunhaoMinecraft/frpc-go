package localports

import "testing"

func TestCountWindowsEstablishedPorts(t *testing.T) {
	output := []byte(`
  TCP    127.0.0.1:50001        127.0.0.1:3389         ESTABLISHED     100
  TCP    127.0.0.1:50002        127.0.0.1:3389         ESTABLISHED     100
  TCP    127.0.0.1:50003        127.0.0.1:8080         ESTABLISHED     200
  TCP    127.0.0.1:50004        127.0.0.1:8080         LISTENING       200
`)
	counts := countWindowsEstablishedPorts(output, map[int]bool{3389: true, 8080: true, 9000: true})
	if counts[3389] != 2 || counts[8080] != 1 || counts[9000] != 0 {
		t.Fatalf("Windows 连接数统计 = %v", counts)
	}
}

func TestCountUnixEstablishedPorts(t *testing.T) {
	output := []byte(`
tcp6       0      0  ::1:50001              ::1:3389               ESTABLISHED
tcp        0      0  127.0.0.1:50002        127.0.0.1:8080         ESTABLISHED
tcp        0      0  127.0.0.1:50003        127.0.0.1:8080         LISTEN
`)
	counts := countUnixEstablishedPorts(output, map[int]bool{3389: true, 8080: true, 9000: true})
	if counts[3389] != 1 || counts[8080] != 1 || counts[9000] != 0 {
		t.Fatalf("Unix 连接数统计 = %v", counts)
	}
}
