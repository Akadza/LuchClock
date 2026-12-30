package deviceproto

import "testing"

func ptr[T any](v T) *T { return &v }

func TestDiagnosticValidation(t *testing.T) {
	good := Diagnostics{Mode:"tracking", I2COK:ptr(true), Magnet:"ok", Motion:"moving",
		TimeSync:"synced", PositionSeconds:ptr(0), TargetSeconds:ptr(43199), ErrorSeconds:ptr(1),
		RSSIDBm:ptr(-127), FreeInternalHeapBytes:ptr(uint32(0)), ActiveFaults:[]Fault{}}
	if err := good.Validate(true); err != nil { t.Fatal(err) }
	cases := []struct{name string; edit func(*Diagnostics); sensorOK bool}{
		{"angle time range",func(d *Diagnostics){d.PositionSeconds=ptr(43200)},true},
		{"negative target",func(d *Diagnostics){d.TargetSeconds=ptr(-1)},true},
		{"too large offset",func(d *Diagnostics){d.ErrorSeconds=ptr(21601)},true},
		{"offset without target",func(d *Diagnostics){d.TargetSeconds=nil},true},
		{"sensor failed and position",func(d *Diagnostics){},false},
		{"contradictory i2c",func(d *Diagnostics){d.I2COK=ptr(false)},true},
		{"missing magnet",func(d *Diagnostics){d.Magnet="missing"},true},
		{"unknown enum",func(d *Diagnostics){d.Magnet="purple"},true},
		{"invalid motion",func(d *Diagnostics){d.Motion="bad"},true},
		{"rssi exceeds bounds",func(d *Diagnostics){d.RSSIDBm=ptr(1)},true},
		{"invalid mode code",func(d *Diagnostics){d.Mode="a b"},true},
		{"too many faults",func(d *Diagnostics){d.ActiveFaults=make([]Fault,9)},true},
		{"fault duplicates",func(d *Diagnostics){f:=Fault{Code:"x",Level:"error"}; d.ActiveFaults=[]Fault{f,f}},true},
	}
	for _, tc:=range cases {
		t.Run(tc.name,func(t *testing.T){
			d := good.Clone();tc.edit(d)
			if d.Validate(tc.sensorOK)==nil {t.Fatal("invalid diagnostics accepted")}
		})
	}
	if err := (&Diagnostics{I2COK:ptr(false), Magnet:"unknown", TargetSeconds:ptr(0)}).Validate(false);err!=nil {t.Fatal(err)}
}

func TestDiagnosticCloneAndUnknown(t *testing.T) {
	var absent *Diagnostics
	if absent.Clone()!=nil {t.Fatal("missing data changed")}
	d := &Diagnostics{I2COK:ptr(false),PositionSeconds:ptr(0),ActiveFaults:[]Fault{}}
	c := d.Clone()
	*c.I2COK=true;*c.PositionSeconds=42
	if *d.I2COK || *d.PositionSeconds!=0 || c.ActiveFaults==nil {
		t.Fatal("snapshot alias or clear state became unknown")
	}
	d.ActiveFaults=[]Fault{{Code:"test",Level:"error"}}
	c=d.Clone();c.ActiveFaults[0].Code="changed"
	if d.ActiveFaults[0].Code!="test" {t.Fatal("fault alias")}
	if (&Diagnostics{}).Clone().ActiveFaults!=nil {t.Fatal("unknown faults became clear")}
}
