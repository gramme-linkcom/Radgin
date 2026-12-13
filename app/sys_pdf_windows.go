package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ---------------------------------------------------------------- PDF pages through Windows.Data.Pdf
//
// Windows 10 and later carry a PDF renderer of their own (the WinRT
// Windows.Data.Pdf API), so a PDF is drawn without a browser, a WebView or
// any library of ours: the pages come back as PNG bytes, which image/png
// decodes. WinRT is plain COM underneath, so it is called here through
// vtables. Every call runs on one locked OS thread of the document's own.

var (
	modCombase = windows.NewLazySystemDLL("combase.dll")
	modShcore  = windows.NewLazySystemDLL("shcore.dll")

	procRoInitialize           = modCombase.NewProc("RoInitialize")
	procRoGetActivationFactory = modCombase.NewProc("RoGetActivationFactory")
	procRoActivateInstance     = modCombase.NewProc("RoActivateInstance")
	procWindowsCreateString    = modCombase.NewProc("WindowsCreateString")
	procWindowsDeleteString    = modCombase.NewProc("WindowsDeleteString")

	procCreateRandomAccessStreamOnFile = modShcore.NewProc("CreateRandomAccessStreamOnFile")
	procCreateStreamOverRandomAccess   = modShcore.NewProc("CreateStreamOverRandomAccessStream")
)

var (
	iidPdfDocumentStatics = windows.GUID{Data1: 0x433A0B5F, Data2: 0xC007, Data3: 0x4788, Data4: [8]byte{0x90, 0xF2, 0x08, 0x14, 0x3D, 0x92, 0x25, 0x99}}
	iidRandomAccessStream = windows.GUID{Data1: 0x905A0FE1, Data2: 0xBC53, Data3: 0x11DF, Data4: [8]byte{0x8C, 0x49, 0x00, 0x1E, 0x4F, 0xC6, 0x86, 0xDA}}
	iidAsyncInfo          = windows.GUID{Data1: 0x00000036, Data2: 0, Data3: 0, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidStream             = windows.GUID{Data1: 0x0000000C, Data2: 0, Data3: 0, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPdfRenderOptions   = windows.GUID{Data1: 0x3C98056F, Data2: 0xB7CF, Data3: 0x4C29, Data4: [8]byte{0x9A, 0x04, 0x52, 0xD9, 0x02, 0x67, 0xF4, 0x25}}
)

// a COM interface pointer: its first word points at the vtable
type rtObj uintptr

func (o rtObj) call(slot int, args ...uintptr) error {
	vtbl := *(*uintptr)(unsafe.Pointer(o))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(o)}, args...)...)
	if int32(r) < 0 {
		return fmt.Errorf("HRESULT 0x%08X", uint32(r))
	}
	return nil
}

func (o rtObj) release() {
	if o != 0 {
		o.call(2)
	}
}

func (o rtObj) query(iid *windows.GUID) (rtObj, error) {
	var out rtObj
	err := o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, err
}

func hresult(r uintptr) error {
	if int32(r) < 0 {
		return fmt.Errorf("HRESULT 0x%08X", uint32(r))
	}
	return nil
}

func hstring(s string) (uintptr, error) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var h uintptr
	r, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h)))
	return h, hresult(r)
}

func activationFactory(class string, iid *windows.GUID) (rtObj, error) {
	h, err := hstring(class)
	if err != nil {
		return 0, err
	}
	defer procWindowsDeleteString.Call(h)
	var f rtObj
	r, _, _ := procRoGetActivationFactory.Call(h, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&f)))
	return f, hresult(r)
}

func activate(class string) (rtObj, error) {
	h, err := hstring(class)
	if err != nil {
		return 0, err
	}
	defer procWindowsDeleteString.Call(h)
	var o rtObj
	r, _, _ := procRoActivateInstance.Call(h, uintptr(unsafe.Pointer(&o)))
	return o, hresult(r)
}

// await waits for an IAsyncOperation / IAsyncAction by asking its status.
func await(op rtObj) error {
	info, err := op.query(&iidAsyncInfo)
	if err != nil {
		return err
	}
	defer info.release()
	for wait := time.Duration(0); ; {
		var st int32
		if err := info.call(7, uintptr(unsafe.Pointer(&st))); err != nil {
			return err
		}
		switch st {
		case 1:
			return nil
		case 2:
			return errors.New(tr("取り消されました"))
		case 3:
			var code int32
			info.call(8, uintptr(unsafe.Pointer(&code)))
			return fmt.Errorf(tr("PDF を読めません (0x%08X)"), uint32(code))
		}
		time.Sleep(wait)
		wait = min(wait+200*time.Microsecond, 5*time.Millisecond)
	}
}

type pdfDoc struct {
	sizes []pdfSize // every page's size in points (1/72 in), read when opened
	req   chan func()
	doc   rtObj // IPdfDocument, used only on the document's thread
}

type pdfSize struct{ W, H float32 }

// openPDF loads a document on a thread of its own.
func openPDF(path string) (*pdfDoc, error) {
	d := &pdfDoc{req: make(chan func())}
	res := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		procRoInitialize.Call(1) // multi-threaded
		doc, err := loadPDF(path)
		if err == nil {
			d.sizes, err = pageSizes(doc)
		}
		res <- err
		if err != nil {
			doc.release()
			return
		}
		d.loop(doc)
	}()
	if err := <-res; err != nil {
		return nil, err
	}
	return d, nil
}

func loadPDF(path string) (rtObj, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var stream rtObj
	r, _, _ := procCreateRandomAccessStreamOnFile.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&iidRandomAccessStream)), uintptr(unsafe.Pointer(&stream)))
	if err := hresult(r); err != nil {
		return 0, fmt.Errorf(tr("ファイルを開けません: %v"), err)
	}
	defer stream.release()
	statics, err := activationFactory("Windows.Data.Pdf.PdfDocument", &iidPdfDocumentStatics)
	if err != nil {
		return 0, fmt.Errorf(tr("この Windows では PDF を表示できません: %v"), err)
	}
	defer statics.release()
	var op rtObj
	if err := statics.call(8, uintptr(stream), uintptr(unsafe.Pointer(&op))); err != nil { // LoadFromStreamAsync
		return 0, err
	}
	defer op.release()
	if err := await(op); err != nil {
		return 0, err
	}
	var doc rtObj
	err = op.call(8, uintptr(unsafe.Pointer(&doc))) // GetResults
	return doc, err
}

func pageSizes(doc rtObj) ([]pdfSize, error) {
	var n uint32
	if err := doc.call(7, uintptr(unsafe.Pointer(&n))); err != nil { // get_PageCount
		return nil, err
	}
	s := make([]pdfSize, n)
	for i := range s {
		pg, err := getPage(doc, i)
		if err != nil {
			return nil, err
		}
		pg.call(10, uintptr(unsafe.Pointer(&s[i]))) // get_Size, in DIPs (1/96 in)
		pg.release()
		s[i].W, s[i].H = s[i].W*72/96, s[i].H*72/96
		if s[i].W <= 0 || s[i].H <= 0 {
			s[i] = pdfSize{612, 792}
		}
	}
	return s, nil
}

func getPage(doc rtObj, i int) (rtObj, error) {
	var pg rtObj
	err := doc.call(6, uintptr(i), uintptr(unsafe.Pointer(&pg)))
	return pg, err
}

func (d *pdfDoc) loop(doc rtObj) {
	d.doc = doc
	for f := range d.req {
		f()
	}
	doc.release()
}

// render draws page i w pixels wide. still is asked first: a page scrolled
// away while it waited in the queue is not drawn (nil, nil).
func (d *pdfDoc) render(i, w int, still func() bool) (img image.Image, err error) {
	type out struct {
		img image.Image
		err error
	}
	res := make(chan out, 1)
	defer func() {
		if recover() != nil { // the document was closed meanwhile
			img, err = nil, errors.New(tr("PDF は閉じられています"))
		}
	}()
	d.req <- func() {
		if still != nil && !still() {
			res <- out{}
			return
		}
		img, err := d.renderNow(i, w)
		res <- out{img, err}
	}
	o := <-res
	return o.img, o.err
}

func (d *pdfDoc) renderNow(i, w int) (image.Image, error) {
	if i < 0 || i >= len(d.sizes) {
		return nil, errors.New(tr("ページがありません"))
	}
	pg, err := getPage(d.doc, i)
	if err != nil {
		return nil, err
	}
	defer pg.release()
	insp, err := activate("Windows.Storage.Streams.InMemoryRandomAccessStream")
	if err != nil {
		return nil, err
	}
	defer insp.release()
	ras, err := insp.query(&iidRandomAccessStream)
	if err != nil {
		return nil, err
	}
	defer ras.release()
	oi, err := activate("Windows.Data.Pdf.PdfPageRenderOptions")
	if err != nil {
		return nil, err
	}
	defer oi.release()
	opts, err := oi.query(&iidPdfRenderOptions)
	if err != nil {
		return nil, err
	}
	defer opts.release()
	sz := d.sizes[i]
	h := max(int(float32(w)*sz.H/sz.W+0.5), 1)
	opts.call(9, uintptr(w))  // put_DestinationWidth
	opts.call(11, uintptr(h)) // put_DestinationHeight
	var op rtObj
	if err := pg.call(7, uintptr(ras), uintptr(opts), uintptr(unsafe.Pointer(&op))); err != nil { // RenderWithOptionsToStreamAsync
		return nil, err
	}
	err = await(op)
	op.release()
	if err != nil {
		return nil, err
	}
	// the PNG bytes, through a classic IStream over the WinRT stream
	var st rtObj
	r, _, _ := procCreateStreamOverRandomAccess.Call(uintptr(ras), uintptr(unsafe.Pointer(&iidStream)), uintptr(unsafe.Pointer(&st)))
	if err := hresult(r); err != nil {
		return nil, err
	}
	defer st.release()
	st.call(5, 0, 0, 0) // Seek(0, STREAM_SEEK_SET)
	var buf bytes.Buffer
	chunk := make([]byte, 64<<10)
	for {
		var n uint32
		err := st.call(3, uintptr(unsafe.Pointer(&chunk[0])), uintptr(len(chunk)), uintptr(unsafe.Pointer(&n))) // Read
		buf.Write(chunk[:n])
		if err != nil || n == 0 {
			break
		}
	}
	return png.Decode(&buf)
}

func (d *pdfDoc) close() {
	defer func() { recover() }()
	close(d.req)
}
