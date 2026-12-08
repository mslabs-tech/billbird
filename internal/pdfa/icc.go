package pdfa

import (
	"bytes"
	"encoding/binary"
	"math"
	"sync"
)

// SRGBProfile liefert ein ICC-Profil (Version 2.1, Monitorklasse) für den sRGB-Farbraum nach IEC 61966-2-1:
// Primärfarben an D50 angepasst (Bradford), Tonwertkurve als Tabelle mit 1024 Stützstellen. Es wird im
// Programm erzeugt, damit keine fremde Profildatei mitgeliefert werden muss.
func SRGBProfile() []byte {
	iccOnce.Do(func() { iccData = buildSRGB() })
	return iccData
}

var (
	iccOnce sync.Once
	iccData []byte
)

func s15f16(v float64) uint32 { return uint32(int32(math.Round(v * 65536))) }

func buildSRGB() []byte {
	be := binary.BigEndian
	xyz := func(x, y, z float64) []byte {
		b := make([]byte, 20)
		copy(b, "XYZ ")
		be.PutUint32(b[8:], s15f16(x))
		be.PutUint32(b[12:], s15f16(y))
		be.PutUint32(b[16:], s15f16(z))
		return b
	}
	desc := func(s string) []byte {
		var b bytes.Buffer
		b.WriteString("desc\x00\x00\x00\x00")
		binary.Write(&b, be, uint32(len(s)+1))
		b.WriteString(s + "\x00")
		b.Write(make([]byte, 4+4+2+1+67)) // Unicode- und ScriptCode-Teil leer
		return b.Bytes()
	}
	text := func(s string) []byte { return append([]byte("text\x00\x00\x00\x00"+s), 0) }
	curve := func() []byte {
		const n = 1024
		b := make([]byte, 12+2*n)
		copy(b, "curv")
		be.PutUint32(b[8:], n)
		for i := 0; i < n; i++ {
			v := float64(i) / (n - 1)
			if v <= 0.04045 {
				v /= 12.92
			} else {
				v = math.Pow((v+0.055)/1.055, 2.4)
			}
			be.PutUint16(b[12+2*i:], uint16(math.Round(v*65535)))
		}
		return b
	}
	trc := curve()
	// D50 genau wie in ICC.1 festgelegt (X 0x0000F6D6, Y 0x00010000, Z 0x0000D32D)
	d50 := []byte("XYZ \x00\x00\x00\x00\x00\x00\xf6\xd6\x00\x01\x00\x00\x00\x00\xd3\x2d")
	type tag struct {
		sig  string
		data []byte
	}
	tags := []tag{
		{"desc", desc("sRGB IEC61966-2.1")},
		{"cprt", text("Public domain")},
		{"wtpt", d50},
		{"rXYZ", xyz(0.4360747, 0.2225045, 0.0139322)},
		{"gXYZ", xyz(0.3850649, 0.7168786, 0.0971045)},
		{"bXYZ", xyz(0.1430804, 0.0606169, 0.7141733)},
		{"rTRC", trc},
		{"gTRC", trc},
		{"bTRC", trc},
	}
	head := 128 + 4 + 12*len(tags)
	var body bytes.Buffer
	table := make([]byte, 4+12*len(tags))
	be.PutUint32(table, uint32(len(tags)))
	trcOff := 0
	for i, t := range tags {
		var off int
		if t.sig[1:] == "TRC" && trcOff != 0 {
			off = trcOff // die drei Kurven teilen sich dieselben Daten
		} else {
			for (head+body.Len())%4 != 0 {
				body.WriteByte(0)
			}
			off = head + body.Len()
			body.Write(t.data)
			if t.sig[1:] == "TRC" {
				trcOff = off
			}
		}
		e := table[4+12*i:]
		copy(e, t.sig)
		be.PutUint32(e[4:], uint32(off))
		be.PutUint32(e[8:], uint32(len(t.data)))
	}
	for (head+body.Len())%4 != 0 {
		body.WriteByte(0)
	}
	size := head + body.Len()
	h := make([]byte, 128)
	be.PutUint32(h[0:], uint32(size))
	be.PutUint32(h[8:], 0x02100000) // Version 2.1
	copy(h[12:], "mntr")
	copy(h[16:], "RGB ")
	copy(h[20:], "XYZ ")
	for i, v := range []uint16{2026, 1, 1, 0, 0, 0} { // Erstellungsdatum des Profils (fest, damit es reproduzierbar ist)
		be.PutUint16(h[24+2*i:], v)
	}
	copy(h[36:], "acsp")
	be.PutUint32(h[64:], 0) // Rendering Intent: perzeptiv
	copy(h[68:], d50[8:])   // Lichtart des Verbindungsfarbraums: D50
	out := append(h, table...)
	return append(out, body.Bytes()...)
}
