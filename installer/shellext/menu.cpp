// menu.cpp: "Radgin で開く" in Windows 11's first right-click menu.
//
// Windows 11 shows only packaged IExplorerCommand handlers there, so this
// DLL is registered through a sparse package (AppxManifest.xml) whose files
// stay in Radgin's own folder. It opens the clicked files or folder in the
// radgin.exe that sits next to the DLL.
//
// Build (w64devkit / MinGW):
//   g++ -O2 -shared -static -o RadginMenu.dll menu.cpp menu.def -lshlwapi -lole32 -luuid -lshell32
#include <windows.h>
#include <shobjidl.h>
#include <shlwapi.h>
#include <new>
#include <string>

// {6E0B6F3B-8D5A-4C3E-9C55-6A2D1B7C9A41}: must match AppxManifest.xml
static const CLSID CLSID_RadginMenu = {0x6e0b6f3b, 0x8d5a, 0x4c3e, {0x9c, 0x55, 0x6a, 0x2d, 0x1b, 0x7c, 0x9a, 0x41}};

static HMODULE g_mod;
static LONG g_refs;

static std::wstring moduleDir() {
	wchar_t p[MAX_PATH];
	DWORD n = GetModuleFileNameW(g_mod, p, MAX_PATH);
	std::wstring s(p, n);
	size_t i = s.find_last_of(L'\\');
	return i == std::wstring::npos ? s : s.substr(0, i);
}

static std::wstring quote(const std::wstring &s) { return L"\"" + s + L"\""; }

class Command : public IExplorerCommand {
	LONG ref = 1;

public:
	Command() { InterlockedIncrement(&g_refs); }
	virtual ~Command() { InterlockedDecrement(&g_refs); }

	IFACEMETHODIMP QueryInterface(REFIID riid, void **ppv) {
		if (riid == IID_IUnknown || riid == IID_IExplorerCommand) {
			*ppv = static_cast<IExplorerCommand *>(this);
			AddRef();
			return S_OK;
		}
		*ppv = nullptr;
		return E_NOINTERFACE;
	}
	IFACEMETHODIMP_(ULONG) AddRef() { return InterlockedIncrement(&ref); }
	IFACEMETHODIMP_(ULONG) Release() {
		LONG r = InterlockedDecrement(&ref);
		if (r == 0) delete this;
		return r;
	}

	IFACEMETHODIMP GetTitle(IShellItemArray *, LPWSTR *name) { return SHStrDupW(L"Radgin で開く", name); }
	IFACEMETHODIMP GetIcon(IShellItemArray *, LPWSTR *icon) {
		return SHStrDupW((moduleDir() + L"\\radgin.exe,0").c_str(), icon);
	}
	IFACEMETHODIMP GetToolTip(IShellItemArray *, LPWSTR *tip) { *tip = nullptr; return E_NOTIMPL; }
	IFACEMETHODIMP GetCanonicalName(GUID *g) { *g = CLSID_RadginMenu; return S_OK; }
	IFACEMETHODIMP GetState(IShellItemArray *, BOOL, EXPCMDSTATE *st) { *st = ECS_ENABLED; return S_OK; }
	IFACEMETHODIMP GetFlags(EXPCMDFLAGS *f) { *f = ECF_DEFAULT; return S_OK; }
	IFACEMETHODIMP EnumSubCommands(IEnumExplorerCommand **e) { *e = nullptr; return E_NOTIMPL; }

	IFACEMETHODIMP Invoke(IShellItemArray *items, IBindCtx *) {
		std::wstring exe = moduleDir() + L"\\radgin.exe";
		std::wstring cmd = quote(exe);
		DWORD n = 0;
		if (items) items->GetCount(&n);
		for (DWORD i = 0; i < n; i++) {
			IShellItem *it = nullptr;
			if (FAILED(items->GetItemAt(i, &it))) continue;
			LPWSTR p = nullptr;
			if (SUCCEEDED(it->GetDisplayName(SIGDN_FILESYSPATH, &p))) {
				cmd += L" " + quote(p);
				CoTaskMemFree(p);
			}
			it->Release();
		}
		STARTUPINFOW si = {sizeof si};
		PROCESS_INFORMATION pi;
		std::wstring dir = moduleDir();
		if (!CreateProcessW(exe.c_str(), &cmd[0], nullptr, nullptr, FALSE, 0, nullptr, dir.c_str(), &si, &pi))
			return HRESULT_FROM_WIN32(GetLastError());
		CloseHandle(pi.hThread);
		CloseHandle(pi.hProcess);
		return S_OK;
	}
};

class Factory : public IClassFactory {
public:
	IFACEMETHODIMP QueryInterface(REFIID riid, void **ppv) {
		if (riid == IID_IUnknown || riid == IID_IClassFactory) {
			*ppv = static_cast<IClassFactory *>(this);
			return S_OK;
		}
		*ppv = nullptr;
		return E_NOINTERFACE;
	}
	IFACEMETHODIMP_(ULONG) AddRef() { return 2; }
	IFACEMETHODIMP_(ULONG) Release() { return 1; }
	IFACEMETHODIMP CreateInstance(IUnknown *outer, REFIID riid, void **ppv) {
		*ppv = nullptr;
		if (outer) return CLASS_E_NOAGGREGATION;
		Command *c = new (std::nothrow) Command();
		if (!c) return E_OUTOFMEMORY;
		HRESULT hr = c->QueryInterface(riid, ppv);
		c->Release();
		return hr;
	}
	IFACEMETHODIMP LockServer(BOOL lock) {
		if (lock) InterlockedIncrement(&g_refs);
		else InterlockedDecrement(&g_refs);
		return S_OK;
	}
};

static Factory g_factory;

extern "C" BOOL WINAPI DllMain(HINSTANCE h, DWORD why, LPVOID) {
	if (why == DLL_PROCESS_ATTACH) {
		g_mod = h;
		DisableThreadLibraryCalls(h);
	}
	return TRUE;
}

extern "C" HRESULT __stdcall DllGetClassObject(REFCLSID clsid, REFIID riid, void **ppv) {
	if (clsid != CLSID_RadginMenu) {
		*ppv = nullptr;
		return CLASS_E_CLASSNOTAVAILABLE;
	}
	return g_factory.QueryInterface(riid, ppv);
}

extern "C" HRESULT __stdcall DllCanUnloadNow() { return g_refs == 0 ? S_OK : S_FALSE; }
