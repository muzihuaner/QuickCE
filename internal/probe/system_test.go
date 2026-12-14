package probe

import "testing"

func TestParseSystemPingDarwin(t *testing.T) {
	text := `PING 1.1.1.1 (1.1.1.1): 56 data bytes
64 bytes from 1.1.1.1: icmp_seq=0 ttl=47 time=282.493 ms
64 bytes from 1.1.1.1: icmp_seq=1 ttl=47 time=353.867 ms

--- 1.1.1.1 ping statistics ---
2 packets transmitted, 2 packets received, 0.0% packet loss
round-trip min/avg/max/stddev = 282.493/318.180/353.867/35.687 ms`
	sent, received, loss, rtts, saw := parseSystemPing(text)
	if !saw || sent != 2 || received != 2 {
		t.Fatalf("sent=%d received=%d saw=%v", sent, received, saw)
	}
	if loss != 0 {
		t.Errorf("loss = %v, 期望 0", loss)
	}
	if len(rtts) != 2 || rtts[0] != 282 || rtts[1] != 354 {
		t.Errorf("rtts = %v, 期望 [282 354]", rtts)
	}
}

func TestParseSystemPingLinux(t *testing.T) {
	text := `PING 1.1.1.1 (1.1.1.1) 56(84) bytes of data.
64 bytes from 1.1.1.1: icmp_seq=1 ttl=57 time=10.1 ms

--- 1.1.1.1 ping statistics ---
2 packets transmitted, 1 received, 50% packet loss, time 1001ms
rtt min/avg/max/mdev = 10.100/10.100/10.100/0.000 ms`
	sent, received, loss, rtts, saw := parseSystemPing(text)
	if !saw || sent != 2 || received != 1 {
		t.Fatalf("sent=%d received=%d saw=%v", sent, received, saw)
	}
	if loss != 0.5 {
		t.Errorf("loss = %v, 期望 0.5", loss)
	}
	if len(rtts) != 1 || rtts[0] != 10 {
		t.Errorf("rtts = %v, 期望 [10]", rtts)
	}
}

func TestParseSystemPingSubMillisecond(t *testing.T) {
	_, _, _, rtts, _ := parseSystemPing("64 bytes from 127.0.0.1: icmp_seq=0 ttl=64 time<1ms")
	if len(rtts) != 1 || rtts[0] != 1 {
		t.Errorf("rtts = %v, 期望 [1]", rtts)
	}
}

func TestParseSystemTracerouteDarwin(t *testing.T) {
	text := `traceroute to 1.1.1.1 (1.1.1.1), 5 hops max, 52 byte packets
 1  192.168.0.1  5.112 ms
 2  * 
 3  1.1.1.1  10.432 ms`
	hops, reached := parseSystemTraceroute(text, "1.1.1.1")
	if !reached {
		t.Fatal("应判定为已到达目标")
	}
	if len(hops) != 3 {
		t.Fatalf("hops = %d, 期望 3", len(hops))
	}
	if hops[0].IP != "192.168.0.1" || hops[0].RTTMS != 5 {
		t.Errorf("hop1 = %+v", hops[0])
	}
	if hops[1].IP != "*" {
		t.Errorf("hop2 IP = %q, 期望 *", hops[1].IP)
	}
	if !hops[2].Reached || hops[2].RTTMS != 10 {
		t.Errorf("hop3 = %+v", hops[2])
	}
}

func TestParseSystemTracerouteLinuxWithHostname(t *testing.T) {
	text := `traceroute to 1.1.1.1 (1.1.1.1), 5 hops max, 60 byte packets
 1  _gateway (192.168.1.1)  1.234 ms
 2  * *
 3  1.1.1.1 (1.1.1.1)  9.876 ms`
	hops, reached := parseSystemTraceroute(text, "1.1.1.1")
	if !reached || len(hops) != 3 {
		t.Fatalf("reached=%v hops=%d", reached, len(hops))
	}
	if hops[0].IP != "192.168.1.1" {
		t.Errorf("hop1 IP = %q", hops[0].IP)
	}
	if hops[2].IP != "1.1.1.1" || !hops[2].Reached {
		t.Errorf("hop3 = %+v", hops[2])
	}
}

func TestParseSystemTracerouteNotReached(t *testing.T) {
	text := `traceroute to 1.1.1.1 (1.1.1.1), 2 hops max, 52 byte packets
 1  192.168.0.1  5.112 ms
 2  *`
	hops, reached := parseSystemTraceroute(text, "1.1.1.1")
	if reached {
		t.Fatal("不应判定为已到达目标")
	}
	if len(hops) != 2 {
		t.Errorf("hops = %d, 期望 2", len(hops))
	}
}
