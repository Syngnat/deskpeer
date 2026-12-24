package icons

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"syngnat.top/deskpeer/internal/ui/desktop/styles"
)

type Size float32

const (
	SizeXS Size = 12
	SizeSM Size = 14
	SizeMD Size = 16
	SizeLG Size = 20
)

type Name uint8

const (
	Monitor Name = iota + 1
	Laptop
	Smartphone
	Shield
	Key
	Link
	Alert
	Info
	ChevronRight
	ChevronLeft
	ChevronDown
	Refresh
	LogOut
	Mail
	Lock
	Eye
	EyeOff
	ArrowRight
	Play
	Search
	Sort
	Server
	Plus
	Close
	Copy
	Check
	Clock
	Keyboard
	More
	Volume
	Sliders
	FileUpload
	Activity
	Settings
	GridCarousel
	ListInspector
	QrCode
	Power
	Download
	Trash
	Star
	StarFilled
	Wifi
	Maximize
	VolumeOff
	Clipboard
	Folder
	ShieldAlert
	Cpu
	User
	Bell
	Grid
	AllWindows
	ShowDesktop
	Terminal
	ArrowLeft
	ArrowUp
	ChevronUp
	File
	HardDrive
	FolderPlus
	Edit
	FolderFilled
	FileArchive
	FileText
	FileImage
	FileMedia
	FileCode
	Camera
	GitDiff
	RotateCcw
	ListChecks
	ArrowLeftRight
	Help
	PanelRight
	PortForward
	maxIconSentinel
)

func wrapStrokeSVG(inner string) *ui.SVG {
	raw := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">` + inner + `</svg>`
	return ui.MustParseSVG([]byte(raw))
}

var registry = map[Name]*ui.SVG{
	Monitor:        wrapStrokeSVG(`<rect x="3" y="3.5" width="18" height="12.5" rx="2"/><path d="M8.5 20.5h7"/><path d="M12 16v4.5"/>`),
	Laptop:         wrapStrokeSVG(`<rect x="4" y="4.5" width="16" height="11.5" rx="2"/><path d="M2.5 19.5h19"/>`),
	Smartphone:     wrapStrokeSVG(`<rect x="6.5" y="2.5" width="11" height="19" rx="2.2"/><path d="M10.5 18h3"/>`),
	Shield:         wrapStrokeSVG(`<path d="M12 3l7.5 3v5.5c0 4.6-3.2 7.9-7.5 9.5-4.3-1.6-7.5-4.9-7.5-9.5V6L12 3z"/><path d="M9.5 12.2l1.8 1.8 3.5-3.6"/>`),
	Key:            wrapStrokeSVG(`<circle cx="7.8" cy="14.8" r="3.8"/><path d="M10.6 12L19.5 4"/><path d="M16 7l2.5 2.5"/><path d="M18.5 4.8l2.2 2.2"/>`),
	Link:           wrapStrokeSVG(`<path d="M10 13.5a4.2 4.2 0 0 0 6 0l2.8-2.8a4.2 4.2 0 0 0-6-6l-1.5 1.5"/><path d="M14 10.5a4.2 4.2 0 0 0-6 0l-2.8 2.8a4.2 4.2 0 0 0 6 6l1.5-1.5"/>`),
	Alert:          wrapStrokeSVG(`<circle cx="12" cy="12" r="8.5"/><path d="M12 8.2v4.3"/><circle cx="12" cy="15.8" r="0.8" fill="currentColor" stroke="none"/>`),
	Info:           wrapStrokeSVG(`<circle cx="12" cy="12" r="8.5"/><path d="M12 15.8v-4.3"/><circle cx="12" cy="8.2" r="0.8" fill="currentColor" stroke="none"/>`),
	ChevronRight:   wrapStrokeSVG(`<path d="M9.5 6.5L15 12l-5.5 5.5"/>`),
	ChevronLeft:    wrapStrokeSVG(`<path d="M14.5 6.5L9 12l5.5 5.5"/>`),
	ChevronDown:    wrapStrokeSVG(`<polyline points="6 9 12 15 18 9"/>`),
	Refresh:        wrapStrokeSVG(`<path d="M20 11a8 8 0 0 0-14.4-4.6L4 8.5"/><path d="M4 4.5v4h4"/><path d="M4 13a8 8 0 0 0 14.4 4.6L20 15.5"/><path d="M20 19.5v-4h-4"/>`),
	LogOut:         wrapStrokeSVG(`<path d="M9.5 20.5H5.5a2 2 0 0 1-2-2v-13a2 2 0 0 1 2-2h4"/><path d="M16 16.5l4.5-4.5L16 7.5"/><path d="M20.5 12H9.5"/>`),
	Mail:           wrapStrokeSVG(`<rect x="3.5" y="5" width="17" height="14" rx="2"/><path d="M3.5 7.5L12 13l8.5-5.5"/>`),
	Lock:           wrapStrokeSVG(`<rect x="4.5" y="11" width="15" height="9.5" rx="2"/><path d="M8 11V7.5a4 4 0 0 1 8 0V11"/>`),
	Eye:            wrapStrokeSVG(`<path d="M2.5 12s3.5-6 9.5-6 9.5 6 9.5 6-3.5 6-9.5 6-9.5-6-9.5-6z"/><circle cx="12" cy="12" r="3"/>`),
	EyeOff:         wrapStrokeSVG(`<path d="M17.5 17.5A10.4 10.4 0 0 1 12 18c-6 0-9.5-6-9.5-6a17.5 17.5 0 0 1 5-5.5"/><path d="M10 5.7A10.2 10.2 0 0 1 12 6c6 0 9.5 6 9.5 6a17.6 17.6 0 0 1-2.4 3.4"/><path d="M14.1 14.1a3 3 0 0 1-4.2-4.2"/><path d="M3.5 3.5l17 17"/>`),
	ArrowRight:     wrapStrokeSVG(`<path d="M4.5 12h15"/><path d="M13 6l6.5 6-6.5 6"/>`),
	Play:           wrapStrokeSVG(`<path d="M6.5 4.8l12.5 7.2-12.5 7.2V4.8z"/>`),
	Search:         wrapStrokeSVG(`<circle cx="10.8" cy="10.8" r="6.8"/><path d="M19.8 19.8l-3.9-3.9"/>`),
	Sort:           wrapStrokeSVG(`<path d="M8 4v16"/><path d="m4.5 7.5 3.5-3.5 3.5 3.5"/><path d="M16 20V4"/><path d="m12.5 16.5 3.5 3.5 3.5-3.5"/>`),
	Server:         wrapStrokeSVG(`<rect x="3.5" y="4" width="17" height="6.5" rx="1.5"/><rect x="3.5" y="13.5" width="17" height="6.5" rx="1.5"/><circle cx="7.5" cy="7.25" r="0.8" fill="currentColor" stroke="none"/><circle cx="7.5" cy="16.75" r="0.8" fill="currentColor" stroke="none"/>`),
	Plus:           wrapStrokeSVG(`<path d="M12 5v14"/><path d="M5 12h14"/>`),
	Close:          wrapStrokeSVG(`<path d="M17.5 6.5l-11 11"/><path d="M6.5 6.5l11 11"/>`),
	Copy:           wrapStrokeSVG(`<rect x="9" y="9" width="11.5" height="11.5" rx="2"/><path d="M5 15H4.5a2 2 0 0 1-2-2V4.5a2 2 0 0 1 2-2H13a2 2 0 0 1 2 2V5"/>`),
	Check:          wrapStrokeSVG(`<path d="M5 12.5l4.5 4.5L19.5 7"/>`),
	Clock:          wrapStrokeSVG(`<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/>`),
	Keyboard:       wrapStrokeSVG(`<rect x="2.5" y="5" width="19" height="14" rx="2.5"/><path d="M6.5 9.5h.01"/><path d="M10.2 9.5h.01"/><path d="M13.8 9.5h.01"/><path d="M17.5 9.5h.01"/><path d="M7.5 13h.01"/><path d="M12 13h.01"/><path d="M16.5 13h.01"/><path d="M7.5 16h9"/>`),
	More:           ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><circle cx="5" cy="12" r="1.5"/><circle cx="12" cy="12" r="1.5"/><circle cx="19" cy="12" r="1.5"/></svg>`)),
	Volume:         wrapStrokeSVG(`<polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"/><path d="M15.5 8.5a5 5 0 0 1 0 7"/><path d="M19 6a8.5 8.5 0 0 1 0 12"/>`),
	Sliders:        wrapStrokeSVG(`<line x1="4" y1="7" x2="14" y2="7"/><line x1="18" y1="7" x2="20" y2="7"/><circle cx="16" cy="7" r="2"/><line x1="4" y1="17" x2="8" y2="17"/><line x1="12" y1="17" x2="20" y2="17"/><circle cx="10" cy="17" r="2"/>`),
	FileUpload:     wrapStrokeSVG(`<path d="M14 3.5H7a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8.5L14 3.5z"/><polyline points="14 3.5 14 8.5 19 8.5"/><path d="M12 17v-5.5"/><path d="m9.5 14 2.5-2.5 2.5 2.5"/>`),
	Activity:       wrapStrokeSVG(`<polyline points="22 12 18 12 15 20 9 4 6 12 2 12"/>`),
	Settings:       wrapStrokeSVG(`<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.08a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51h.08a1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.08a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>`),
	GridCarousel:   wrapStrokeSVG(`<rect x="7" y="4" width="10" height="16" rx="2"/><path d="M3.5 7v10"/><path d="M20.5 7v10"/>`),
	ListInspector:  wrapStrokeSVG(`<line x1="8" y1="6" x2="21" y2="6"/><line x1="8" y1="12" x2="21" y2="12"/><line x1="8" y1="18" x2="21" y2="18"/><circle cx="4" cy="6" r="1" fill="currentColor" stroke="none"/><circle cx="4" cy="12" r="1" fill="currentColor" stroke="none"/><circle cx="4" cy="18" r="1" fill="currentColor" stroke="none"/>`),
	QrCode:         wrapStrokeSVG(`<rect x="3.5" y="3.5" width="6.5" height="6.5" rx="1"/><rect x="14" y="3.5" width="6.5" height="6.5" rx="1"/><rect x="3.5" y="14" width="6.5" height="6.5" rx="1"/><path d="M14 14h3v3h-3z"/><path d="M18.5 18.5h2"/><path d="M18.5 14v2"/>`),
	Power:          wrapStrokeSVG(`<path d="M12 3v9"/><path d="M18.4 6.6a9 9 0 1 1-12.8 0"/>`),
	Download:       wrapStrokeSVG(`<path d="M12 4v11"/><path d="m7.5 11 4.5 4.5 4.5-4.5"/><path d="M4.5 19.5h15"/>`),
	Trash:          wrapStrokeSVG(`<path d="M4 7h16"/><path d="M9.5 7V4.5a1 1 0 0 1 1-1h3a1 1 0 0 1 1 1V7"/><path d="M6.5 7l1 12.5a1.5 1.5 0 0 0 1.5 1.5h6a1.5 1.5 0 0 0 1.5-1.5L17.5 7"/>`),
	Star:           wrapStrokeSVG(`<polygon points="12 3 14.9 8.9 21.4 9.8 16.7 14.4 17.8 20.8 12 17.8 6.2 20.8 7.3 14.4 2.6 9.8 9.1 8.9 12 3"/>`),
	StarFilled:     ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><polygon points="12 3 14.9 8.9 21.4 9.8 16.7 14.4 17.8 20.8 12 17.8 6.2 20.8 7.3 14.4 2.6 9.8 9.1 8.9 12 3"/></svg>`)),
	Wifi:           wrapStrokeSVG(`<path d="M5 12.6a10 10 0 0 1 14 0"/><path d="M8.5 16.1a5 5 0 0 1 7 0"/><circle cx="12" cy="19.5" r="0.9" fill="currentColor" stroke="none"/>`),
	Maximize:       wrapStrokeSVG(`<polyline points="15 3 21 3 21 9"/><polyline points="9 21 3 21 3 15"/><line x1="21" y1="3" x2="14" y2="10"/><line x1="3" y1="21" x2="10" y2="14"/>`),
	VolumeOff:      wrapStrokeSVG(`<polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"/><line x1="22" y1="9" x2="16" y2="15"/><line x1="16" y1="9" x2="22" y2="15"/>`),
	Clipboard:      wrapStrokeSVG(`<rect x="8" y="2.5" width="8" height="4" rx="1"/><path d="M16 4.5h2a2 2 0 0 1 2 2V19a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6.5a2 2 0 0 1 2-2h2"/>`),
	Folder:         wrapStrokeSVG(`<path d="M3.5 6.5a2 2 0 0 1 2-2h4.2l2 2.2h6.8a2 2 0 0 1 2 2V18a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2V6.5z"/>`),
	ShieldAlert:    wrapStrokeSVG(`<path d="M12 3l7.5 3v5.5c0 4.6-3.2 7.9-7.5 9.5-4.3-1.6-7.5-4.9-7.5-9.5V6L12 3z"/><path d="M12 8.5v4"/><circle cx="12" cy="15.8" r="0.8" fill="currentColor" stroke="none"/>`),
	Cpu:            wrapStrokeSVG(`<rect x="6" y="6" width="12" height="12" rx="2"/><rect x="9.5" y="9.5" width="5" height="5" rx="0.8"/><path d="M9 2.5v3.5M15 2.5v3.5M9 18v3.5M15 18v3.5M2.5 9h3.5M2.5 15h3.5M18 9h3.5M18 15h3.5"/>`),
	User:           wrapStrokeSVG(`<circle cx="12" cy="8.5" r="3.8"/><path d="M4.8 20.2c1.2-3.3 4-5.2 7.2-5.2s6 1.9 7.2 5.2"/>`),
	Bell:           wrapStrokeSVG(`<path d="M18 9.2a6 6 0 0 0-12 0c0 4.6-1.8 5.8-1.8 5.8h15.6S18 13.8 18 9.2z"/><path d="M10.2 18.7a2 2 0 0 0 3.6 0"/>`),
	Grid:           wrapStrokeSVG(`<rect x="4" y="4" width="6.6" height="6.6" rx="1.6"/><rect x="13.4" y="4" width="6.6" height="6.6" rx="1.6"/><rect x="4" y="13.4" width="6.6" height="6.6" rx="1.6"/><rect x="13.4" y="13.4" width="6.6" height="6.6" rx="1.6"/>`),
	AllWindows:     wrapStrokeSVG(`<rect x="3" y="4" width="18" height="16" rx="2"/><line x1="3" y1="12.5" x2="21" y2="12.5"/><line x1="13" y1="4" x2="13" y2="12.5"/><line x1="9" y1="12.5" x2="9" y2="20"/><line x1="15" y1="12.5" x2="15" y2="20"/>`),
	ShowDesktop:    wrapStrokeSVG(`<rect x="3" y="3.5" width="18" height="12.5" rx="2"/><path d="M8.5 20.5h7"/><path d="M12 16v4.5"/><circle cx="7.5" cy="7.5" r="0.85" fill="currentColor" stroke="none"/><circle cx="11" cy="7.5" r="0.85" fill="currentColor" stroke="none"/><circle cx="7.5" cy="11.2" r="0.85" fill="currentColor" stroke="none"/><circle cx="11" cy="11.2" r="0.85" fill="currentColor" stroke="none"/>`),
	Terminal:       wrapStrokeSVG(`<rect x="3" y="4" width="18" height="16" rx="2.2"/><polyline points="7.5 9.5 10.5 12.2 7.5 15"/><line x1="12.5" y1="15" x2="16.5" y2="15"/>`),
	ArrowLeft:      wrapStrokeSVG(`<path d="M19.5 12h-15"/><path d="M11 6l-6.5 6 6.5 6"/>`),
	ArrowUp:        wrapStrokeSVG(`<path d="M12 19.5v-15"/><path d="M6 11l6-6.5 6 6.5"/>`),
	ChevronUp:      wrapStrokeSVG(`<polyline points="6 15 12 9 18 15"/>`),
	File:           wrapStrokeSVG(`<path d="M14 3.5H7a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8.5L14 3.5z"/><polyline points="14 3.5 14 8.5 19 8.5"/>`),
	HardDrive:      wrapStrokeSVG(`<line x1="3.5" y1="12" x2="20.5" y2="12"/><path d="M5.4 5.5 3.5 12v6a2 2 0 0 0 2 2h13a2 2 0 0 0 2-2v-6l-1.9-6.5A2 2 0 0 0 16.7 4H7.3a2 2 0 0 0-1.9 1.5z"/><circle cx="7.5" cy="16" r="0.8" fill="currentColor" stroke="none"/><circle cx="11" cy="16" r="0.8" fill="currentColor" stroke="none"/>`),
	FolderPlus:     wrapStrokeSVG(`<path d="M3.5 6.5a2 2 0 0 1 2-2h4.2l2 2.2h6.8a2 2 0 0 1 2 2V18a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2V6.5z"/><path d="M12 10.5v5"/><path d="M9.5 13h5"/>`),
	Edit:           wrapStrokeSVG(`<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4L16.5 3.5z"/>`),
	FolderFilled:   ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M3.5 6.5A2.5 2.5 0 0 1 6 4h3.6a2 2 0 0 1 1.5.68L12.5 6.3H18a2.5 2.5 0 0 1 2.5 2.5V17.5A2.5 2.5 0 0 1 18 20H6a2.5 2.5 0 0 1-2.5-2.5v-11z"/></svg>`)),
	FileArchive:    wrapStrokeSVG(`<path d="M14 3.5H7a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8.5L14 3.5z"/><polyline points="14 3.5 14 8.5 19 8.5"/><path d="M10 11h1.5M10 14h1.5M10 17h1.5"/>`),
	FileText:       wrapStrokeSVG(`<path d="M14 3.5H7a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8.5L14 3.5z"/><polyline points="14 3.5 14 8.5 19 8.5"/><line x1="8.5" y1="12.5" x2="15.5" y2="12.5"/><line x1="8.5" y1="16" x2="13.5" y2="16"/>`),
	FileImage:      wrapStrokeSVG(`<rect x="3.5" y="4.5" width="17" height="15" rx="2.2"/><circle cx="9" cy="9.5" r="1.4"/><path d="m20.5 15.5-4.5-4.5-6.5 6.5"/>`),
	FileMedia:      wrapStrokeSVG(`<rect x="3.5" y="4.5" width="17" height="15" rx="2.2"/><polygon points="10 9 16 12 10 15 10 9"/>`),
	FileCode:       wrapStrokeSVG(`<rect x="3.5" y="4.5" width="17" height="15" rx="2.2"/><polyline points="8 10 11 12.5 8 15"/><line x1="13" y1="15" x2="16.5" y2="15"/>`),
	Camera:         wrapStrokeSVG(`<path d="M4 8.5A2 2 0 0 1 6 6.5h2.2l1.5-2h4.6l1.5 2H18a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-9z"/><circle cx="12" cy="13" r="3.2"/>`),
	GitDiff:        wrapStrokeSVG(`<circle cx="6" cy="6" r="2.2"/><circle cx="6" cy="18" r="2.2"/><circle cx="18" cy="18" r="2.2"/><path d="M6 8.2v7.6"/><path d="M18 15.8V9.5a2.5 2.5 0 0 0-2.5-2.5H12"/><polyline points="14 5 11.5 7 14 9"/>`),
	RotateCcw:      wrapStrokeSVG(`<path d="M3.5 12a8.5 8.5 0 1 0 2.5-6.1L3.5 8.5"/><path d="M3.5 4v4.5H8"/>`),
	ListChecks:     wrapStrokeSVG(`<polyline points="3.5 7 5 8.5 7.5 5.5"/><line x1="10.5" y1="7" x2="20.5" y2="7"/><polyline points="3.5 12.5 5 14 7.5 11"/><line x1="10.5" y1="12.5" x2="20.5" y2="12.5"/><polyline points="3.5 18 5 19.5 7.5 16.5"/><line x1="10.5" y1="18" x2="20.5" y2="18"/>`),
	ArrowLeftRight: wrapStrokeSVG(`<path d="M16 4l4 4-4 4"/><path d="M20 8H4"/><path d="M8 20l-4-4 4-4"/><path d="M4 16h16"/>`),
	Help:           wrapStrokeSVG(`<circle cx="12" cy="12" r="8.5"/><path d="M9.6 9.4a2.5 2.5 0 0 1 4.7.9c0 1.6-2.3 2.1-2.3 3.4"/><circle cx="12" cy="16.4" r="0.8" fill="currentColor" stroke="none"/>`),
	PanelRight:     wrapStrokeSVG(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M15 4v16"/>`),
	PortForward:    wrapStrokeSVG(`<circle cx="5.5" cy="7.5" r="2.2"/><circle cx="18.5" cy="16.5" r="2.2"/><path d="M7.7 7.5h7.8l-2.3-2.3"/><path d="M15.5 7.5l-2.3 2.3"/><path d="M16.3 16.5H8.5l2.3-2.3"/><path d="M8.5 16.5l2.3 2.3"/>`),
}

type FileCategory uint8

const (
	FileCatGeneric FileCategory = iota
	FileCatFolder
	FileCatArchive
	FileCatDoc
	FileCatImage
	FileCatMedia
	FileCatCode
)

// ClassifyFile picks a crisp vector icon and semantic category for a filename.
func ClassifyFile(name string, isDir bool) (Name, FileCategory) {
	if isDir {
		return FolderFilled, FileCatFolder
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	switch ext {
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".rar", ".dmg", ".iso", ".pkg", ".deb", ".rpm":
		return FileArchive, FileCatArchive
	case ".pdf", ".md", ".markdown", ".txt", ".rtf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".csv", ".log":
		return FileText, FileCatDoc
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".ico", ".heic", ".avif", ".tiff":
		return FileImage, FileCatImage
	case ".mp4", ".mov", ".mkv", ".avi", ".webm", ".m4v", ".mp3", ".wav", ".flac", ".aac", ".m4a", ".ogg":
		return FileMedia, FileCatMedia
	case ".go", ".rs", ".py", ".js", ".ts", ".tsx", ".jsx", ".kt", ".kts", ".java", ".swift", ".c", ".h", ".cpp", ".cc",
		".sh", ".zsh", ".bash", ".ps1", ".bat", ".cmd", ".exe", ".msi", ".app", ".dll", ".so", ".dylib",
		".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".env", ".xml", ".html", ".css", ".sql", ".properties":
		return FileCode, FileCatCode
	default:
		return File, FileCatGeneric
	}
}

func SVG(name Name) *ui.SVG {
	s, ok := registry[name]
	if !ok {
		return registry[Info]
	}
	return s
}

func AllNames() []Name {
	out := make([]Name, 0, int(maxIconSentinel)-1)
	for n := Monitor; n < maxIconSentinel; n++ {
		out = append(out, n)
	}
	return out
}

var (
	ginkgoOnce  sync.Once
	ginkgoLight *ui.SVG
	ginkgoDark  *ui.SVG
)

func colorHex6(c ui.Color) string {
	s := c.SRGB()
	return fmt.Sprintf("#%02X%02X%02X", s.R, s.G, s.B)
}

func buildGinkgoSVG(t styles.Tokens) *ui.SVG {
	markup := fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d"><path d=%q fill=%q/><path d=%q fill=%q/><rect x="%v" y="%v" width="%v" height="%v" rx="%v" fill=%q/></svg>`,
		styles.GinkgoViewBoxSize, styles.GinkgoViewBoxSize,
		styles.GinkgoRightLobePath, colorHex6(t.GinkgoRightFill),
		styles.GinkgoLeftLobePath, colorHex6(t.GinkgoLeftFill),
		styles.GinkgoStemX, styles.GinkgoStemY, styles.GinkgoStemWidth, styles.GinkgoStemHeight, styles.GinkgoStemRadius,
		colorHex6(t.GinkgoStemFill),
	)
	return ui.MustParseSVG([]byte(markup))
}

func BrandGinkgoSVG(dark bool) *ui.SVG {
	ginkgoOnce.Do(func() {
		ginkgoLight = buildGinkgoSVG(styles.Resolve(false, false))
		ginkgoDark = buildGinkgoSVG(styles.Resolve(true, false))
	})
	if dark {
		return ginkgoDark
	}
	return ginkgoLight
}
