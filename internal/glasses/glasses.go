// Package glasses reads the head tracking of VITURE XR glasses plugged into this computer, so the
// VR page can show its theater on them: the screen stays put in the room while you look round (and,
// on glasses that track position -- the Luma Ultra's 6DoF -- while you lean in or step about).
//
// It uses VITURE's own library (their XR Glasses SDK), loaded at run time like the 2D-to-3D
// runtime: it is VITURE's, not ours to put in Big Top's source, so it is downloaded the first time
// glasses are used (VITURE's licence lets it go out as part of a program made for their glasses).
// Every model has rotation (3DoF); the Luma Ultra ("Carina") also position. Starting also switches
// the glasses to their 3D mode (3840 wide: one picture per eye), and stopping puts the mode back.
package glasses

import (
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Pose: where the head is. Q is the rotation (x, y, z, w), P the position in metres, both in the
// usual 3D-graphics frame (x right, y up, z toward you). Six: P is a real position (6DoF); else it
// comes from a model of a head turning on a neck, or is zero.
type Pose struct {
	Q      [4]float32 `json:"q"`
	P      [3]float32 `json:"p"`
	Stable bool       `json:"stable"` // the tracking is sure of itself (6DoF loses it now and then)
	Six    bool       `json:"six"`
	T      int64      `json:"t"` // when (Unix ms)
}

// Status: for the page (whether to offer glasses, and what's going on).
type Status struct {
	Supported bool   `json:"supported"`        // this kind of computer has VITURE's library
	Installed bool   `json:"installed"`        // ... downloaded
	State     string `json:"state,omitempty"`  // "downloading", "starting"
	Error     string `json:"error,omitempty"`  // the last start's trouble
	Found     bool   `json:"found"`            // glasses are plugged in
	Device    string `json:"device,omitempty"` // their name ("Luma Ultra")
	SixDoF    bool   `json:"sixDoF"`           // they can track position
	On        bool   `json:"on"`               // tracking now
	Mode      int    `json:"mode,omitempty"`   // 3 or 6 (when on)
}

type Manager struct {
	Dir string // where VITURE's library goes (<data>/viture)

	mu       sync.Mutex
	sdk      *sdk
	h        uintptr // the device, while on
	pid      int
	carina   bool
	six      bool
	prevMode int // the display mode before we switched to 3D (put back at Stop)
	st       Status
	pose     Pose // the latest from the older models' callback
	poseMu   sync.Mutex
	found    []int
	foundAt  time.Time
	users    int       // pose streams open
	idleAt   time.Time // when the last one closed
}

func New(dataDir string) *Manager {
	m := &Manager{Dir: filepath.Join(dataDir, "viture")}
	go m.idleStop()
	return m
}

// Status: what's installed and plugged in (the USB list is read at most every 2 s)
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.st
	st.Supported = pkgFor() != nil
	st.Installed = m.installed()
	if st.On {
		st.Found = true
		return st
	}
	if time.Since(m.foundAt) > 2*time.Second {
		m.found = findDevices()
		m.foundAt = time.Now()
	}
	st.Found = len(m.found) > 0
	if st.Found {
		pid := m.found[0]
		st.Device = "VITURE glasses"
		st.SixDoF = carinaPIDs[pid]
		if s := m.loadedLocked(); s != nil {
			if n := s.marketName(pid); n != "" {
				st.Device = n
			}
		} else if n, ok := knownNames[pid]; ok {
			st.Device = n
		}
	}
	return st
}

// Start: tracking on (6DoF when the glasses can and six is asked for), the glasses in 3D mode.
// The library is downloaded first if it isn't here.
func (m *Manager) Start(six bool) error {
	m.mu.Lock()
	if m.st.On {
		on6 := m.six
		m.mu.Unlock()
		if on6 == (six && m.carina) {
			return nil
		}
		m.Stop() // (another mode: start again)
		m.mu.Lock()
	}
	if m.st.State != "" {
		m.mu.Unlock()
		return errors.New("already " + m.st.State)
	}
	if !m.installed() {
		if pkgFor() == nil {
			m.mu.Unlock()
			return fmt.Errorf("VITURE's library isn't available for %s yet", platform())
		}
		m.st.State = "downloading"
		m.mu.Unlock()
		err := m.install()
		m.mu.Lock()
		m.st.State = ""
		if err != nil {
			m.st.Error = err.Error()
			m.mu.Unlock()
			return err
		}
	}
	m.st.State = "starting"
	m.st.Error = ""
	err := m.startLocked(six)
	m.st.State = ""
	if err != nil {
		m.st.Error = err.Error()
	}
	m.mu.Unlock()
	return err
}

func (m *Manager) startLocked(six bool) error {
	s := m.loadedLocked()
	if s == nil {
		return errors.New("VITURE's library didn't load")
	}
	found := findDevices()
	m.found, m.foundAt = found, time.Now()
	pid := 0
	for _, p := range found {
		if s.validPID(p) {
			pid = p
			break
		}
	}
	if pid == 0 {
		return errors.New("no VITURE glasses are plugged in")
	}
	h := s.create(pid)
	if h == 0 {
		return errors.New("the glasses didn't answer (is SpaceWalker or another app using them? quit it)")
	}
	carina := s.deviceType(h) == deviceCarina
	if carina {
		s.setDoF(h, six)
	}
	if rc := s.initialize(h); rc != 0 {
		s.destroy(h)
		return fmt.Errorf("the glasses didn't start (error %d): is SpaceWalker or another app using them? quit it", rc)
	}
	if !carina {
		s.registerPose(h, m.onPose)
	}
	if rc := s.start(h); rc != 0 {
		s.shutdown(h)
		s.destroy(h)
		return fmt.Errorf("the glasses didn't start tracking (error %d)", rc)
	}
	if !carina {
		if s.nativeDoF(pid) {
			s.nativeSetMode(h, 0) // (the Beast: the head tracked here, not by the glasses' own screen)
		}
		freq := imuFreqHigh
		for freq > imuFreqLow && !s.supportsFreq(pid, imuModePose, freq) {
			freq--
		}
		if rc := s.openIMU(h, imuModePose, freq); rc != 0 {
			log.Printf("glasses: open_imu: %d", rc)
		}
	}
	m.prevMode = s.displayMode(h)
	if rc := s.switch3D(h, true); rc != 0 {
		log.Printf("glasses: 3D mode: %d (press the glasses' own 3D button)", rc)
	}
	m.h, m.pid, m.carina, m.six = h, pid, carina, carina && six
	m.st.On = true
	m.st.Mode = 3
	if m.six {
		m.st.Mode = 6
	}
	m.st.Device = s.marketName(pid)
	m.st.SixDoF = carina
	m.idleAt = time.Now()
	log.Printf("glasses: %s tracking (%dDoF)", m.st.Device, m.st.Mode)
	return nil
}

// Stop: tracking off, the display mode as it was (2D), the glasses free for other apps.
func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.st.On {
		return
	}
	s := m.sdk
	if m.prevMode > 0 && !is3DMode(m.prevMode) {
		s.switch3D(m.h, false)
	}
	if !m.carina {
		s.closeIMU(m.h, imuModePose)
	}
	s.stop(m.h)
	s.shutdown(m.h)
	s.destroy(m.h)
	m.h = 0
	m.st.On = false
	m.st.Mode = 0
	log.Printf("glasses: tracking off")
}

// Pose: the head now
func (m *Manager) Pose() (Pose, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.st.On {
		return Pose{}, false
	}
	if !m.carina {
		m.poseMu.Lock()
		p := m.pose
		m.poseMu.Unlock()
		return p, p.T != 0
	}
	var raw [7]float32
	status := 1
	if m.sdk.carinaPose(m.h, &raw, &status) != 0 {
		return Pose{}, false
	}
	// [px, py, pz, qw, qx, qy, qz], already in the graphics frame
	return Pose{P: [3]float32{raw[0], raw[1], raw[2]}, Q: [4]float32{raw[4], raw[5], raw[6], raw[3]},
		Stable: status == 0, Six: m.six, T: time.Now().UnixMilli()}, true
}

// Recenter: the tracking's own origin here (the page recenters its view itself; this keeps 6DoF's
// numbers small)
func (m *Manager) Recenter() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.On && m.carina {
		var raw [7]float32
		st := 1
		if m.sdk.carinaPose(m.h, &raw, &st) == 0 {
			m.sdk.carinaResetOrigin(m.h, &raw)
		}
	}
}

// onPose: the older models' pose, [roll, pitch, yaw, qw, qx, qy, qz] with x north, y west, z up --
// turned into the graphics frame (x right, y up, z back: x = -west, y = up, z = -north)
func (m *Manager) onPose(d []float32) {
	if len(d) < 7 {
		return
	}
	w, x, y, z := d[3], d[4], d[5], d[6]
	q := [4]float32{-y, z, -x, w}
	n := float32(math.Sqrt(float64(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3])))
	if n == 0 {
		return
	}
	for i := range q {
		q[i] /= n
	}
	m.poseMu.Lock()
	m.pose = Pose{Q: q, Stable: true, T: time.Now().UnixMilli()}
	m.poseMu.Unlock()
}

// Use / Done: a page reading the pose (the glasses are let go of 20 s after the last one stops,
// so a closed tab doesn't keep them from SpaceWalker)
func (m *Manager) Use() {
	m.mu.Lock()
	m.users++
	m.mu.Unlock()
}
func (m *Manager) Done() {
	m.mu.Lock()
	m.users--
	if m.users <= 0 {
		m.users = 0
		m.idleAt = time.Now()
	}
	m.mu.Unlock()
}

func (m *Manager) idleStop() {
	for range time.Tick(5 * time.Second) {
		m.mu.Lock()
		idle := m.st.On && m.users == 0 && time.Since(m.idleAt) > 20*time.Second
		m.mu.Unlock()
		if idle {
			m.Stop()
		}
	}
}

func (m *Manager) loadedLocked() *sdk {
	if m.sdk != nil {
		return m.sdk
	}
	pk := pkgFor()
	if pk == nil || !m.installed() {
		return nil
	}
	s, err := loadSDK(filepath.Join(m.Dir, platform(), pk.Lib))
	if err != nil {
		m.st.Error = err.Error()
		log.Printf("glasses: %v", err)
		return nil
	}
	m.sdk = s
	return s
}

func platform() string { return runtime.GOOS + "-" + runtime.GOARCH }

func exists(p string) bool { _, err := os.Stat(p); return err == nil }
