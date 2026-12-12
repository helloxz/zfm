package platform

import "testing"

// TestParseOSRelease 覆盖常见发行版的 os-release 写法，验证上报值稳定且可读。
// 解析是纯函数，因此在 macOS/Windows 上也能直接跑这些 Linux 用例。
func TestParseOSRelease(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{
			name: "ubuntu uses name+version_id instead of PRETTY_NAME",
			data: "NAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nPRETTY_NAME=\"Ubuntu 24.04.1 LTS\"\nID=ubuntu\n",
			want: "Ubuntu 24.04",
		},
		{
			name: "debian drops codename suffix",
			data: "PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nNAME=\"Debian GNU/Linux\"\nVERSION_ID=\"12\"\n",
			want: "Debian GNU/Linux 12",
		},
		{
			name: "arch has no VERSION_ID",
			data: "NAME=\"Arch Linux\"\nPRETTY_NAME=\"Arch Linux\"\nID=arch\n",
			want: "Arch Linux",
		},
		{
			name: "unquoted values and crlf",
			data: "NAME=Fedora Linux\r\nVERSION_ID=41\r\nPRETTY_NAME=\"Fedora Linux 41 (Workstation Edition)\"\r\n",
			want: "Fedora Linux 41",
		},
		{
			name: "fallback to PRETTY_NAME without NAME",
			data: "PRETTY_NAME=\"openSUSE Leap 15.6\"\nID=opensuse-leap\n",
			want: "openSUSE Leap 15.6",
		},
		{
			name: "quoted escape sequences",
			data: "NAME=\"My \\\"OS\\\"\"\nVERSION_ID='1'\n",
			want: "My \"OS\" 1",
		},
		{
			name: "comments and blank lines ignored",
			data: "# comment\n\n  NAME=\"NixOS\"  \nVERSION_ID=\"24.11\"\n",
			want: "NixOS 24.11",
		},
		{
			name: "empty input",
			data: "",
			want: "",
		},
		{
			name: "no useful keys",
			data: "ID=foo\nVERSION=\"1.2\"\n",
			want: "",
		},
		{
			name: "unbalanced quote is kept as-is",
			data: "NAME=\"Broken\n",
			want: "\"Broken",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseOSRelease([]byte(tc.data)); got != tc.want {
				t.Fatalf("parseOSRelease() = %q, want %q", got, tc.want)
			}
		})
	}
}
