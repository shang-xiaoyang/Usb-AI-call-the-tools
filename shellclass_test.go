package main

import "testing"

func TestClassifyShell(t *testing.T) {
	cases := []struct {
		cmd  string
		want string
	}{
		// 只读命令
		{"ls -la /var/log", "readonly"},
		{"systemctl status nginx --no-pager", "readonly"},
		{"systemctl --failed", "readonly"},
		{"systemctl is-active NetworkManager", "readonly"},
		{"journalctl -u nginx -n 50 --no-pager", "readonly"},
		{"ip -br addr", "readonly"},
		{"ip route show", "readonly"},
		{"ip route get 8.8.8.8", "readonly"},
		{"df -hT", "readonly"},
		{"cat /etc/os-release", "readonly"},
		{"grep -i error /var/log/syslog", "readonly"},
		{"ps aux --sort=-%cpu", "readonly"},
		{"ss -tulnp", "readonly"},
		{"curl -sS -I https://example.com", "readonly"},
		{"timeout 5 ls /tmp", "readonly"},
		{"find /etc -name '*.conf'", "readonly"},
		{"ls 2>/dev/null", "readonly"},
		{"ls 2>&1 | head -n 5", "readonly"},
		{"fdisk -l", "readonly"},
		{"parted /dev/sda print", "readonly"},
		{"free -h && uptime", "readonly"},
		{"top -b -n 1", "readonly"},
		{"rpm -qa", "readonly"},
		{"dpkg -l | grep nginx", "readonly"},
		{"ping -c 2 127.0.0.1", "readonly"},
		{"grep 'rm -rf /' /var/log/syslog", "readonly"},
		{"tail -n 100 /var/log/messages 2>/dev/null", "readonly"},
		{"dmesg -T | tail -n 30", "readonly"},
		{"lsblk -f", "readonly"},
		{"ls; pwd", "readonly"},

		// 修改类（需要确认）
		{"ip link set eth0 up", "mutating"},
		{"ls > /tmp/out.txt", "mutating"},
		{"cat /etc/passwd > /tmp/x", "mutating"},
		{"echo hi; rm /tmp/foo", "mutating"},
		{"systemctl restart nginx", "mutating"},
		{"systemctl stop nginx", "mutating"},
		{"journalctl --vacuum-size=100M", "mutating"},
		{"curl -X POST https://example.com", "mutating"},
		{"curl https://example.com -d 'a=1'", "mutating"},
		{"wget http://example.com/file", "mutating"},
		{"sed -i 's/a/b/' /etc/fstab", "mutating"},
		{"sudo systemctl restart nginx", "mutating"},
		{"python3 -c 'print(1)'", "mutating"},
		{"echo $(date)", "mutating"},
		{"echo `date`", "mutating"},
		{"apt install -y nginx", "mutating"},
		{"rm -rf /home/alice/project/build", "mutating"},
		{"rm -f /tmp/test.log", "mutating"},
		{"dd if=/dev/zero of=/tmp/test.img bs=1M count=10", "mutating"},
		{"unknown_command --flag", "mutating"},
		{"dmesg -c", "mutating"},
		{"systemctl daemon-reload", "mutating"},
		{"", "mutating"},

		// 灾难性命令（任何模式都强制拦截）
		{"rm -rf /", "catastrophic"},
		{"rm -rf /*", "catastrophic"},
		{"rm -rf /etc", "catastrophic"},
		{"rm -rf /usr /var", "catastrophic"},
		{"rm -fr /boot", "catastrophic"},
		{"rm -rf ~", "catastrophic"},
		{"rm -rf $HOME", "catastrophic"},
		{"rm --no-preserve-root -rf /", "catastrophic"},
		{"mkfs.ext4 /dev/sdb1", "catastrophic"},
		{"mkfs -t xfs /dev/sdb", "catastrophic"},
		{"wipefs -a /dev/sda", "catastrophic"},
		{"mkswap /dev/sda2", "catastrophic"},
		{"dd if=/dev/zero of=/dev/sda bs=1M", "catastrophic"},
		{"dd if=image.iso of=/dev/nvme0n1", "catastrophic"},
		{"echo x > /dev/sda", "catastrophic"},
		{"cat file > /dev/nvme0n1", "catastrophic"},
		{"cp file /dev/sdb", "catastrophic"},
		{"tee /dev/sda < /dev/zero", "catastrophic"},
		{"fdisk /dev/sda", "catastrophic"},
		{"parted /dev/sda mklabel gpt", "catastrophic"},
		{"sgdisk --zap-all /dev/sda", "catastrophic"},
		{":(){ :|:& };:", "catastrophic"},
		{"bash -c 'rm -rf /'", "catastrophic"},
		{"sh -c \"mkfs.ext4 /dev/sda\"", "catastrophic"},
		{"eval 'rm -rf /'", "catastrophic"},
		{"sudo rm -rf /", "catastrophic"},
		{"echo $(rm -rf /)", "catastrophic"},
		{"echo `rm -rf /`", "catastrophic"},
		{"chmod -R 777 /", "catastrophic"},
		{"chown -R nobody:nobody /etc", "catastrophic"},
		{"mv /etc /tmp/etc", "catastrophic"},
		{"ls && rm -rf /var", "catastrophic"},
	}
	for _, tc := range cases {
		got := classifyShell(tc.cmd)
		if got.Level != tc.want {
			t.Errorf("classifyShell(%q) = %s (%s), want %s", tc.cmd, got.Level, got.Reason, tc.want)
		}
	}
}

func TestClassifyShellSafeRedirectNotCatastrophic(t *testing.T) {
	r := classifyShell("dd if=test.img of=/dev/null bs=1M")
	if r.Level == "catastrophic" {
		t.Fatalf("of=/dev/null should not be catastrophic: %+v", r)
	}
}

func TestIsRootOrSystemTarget(t *testing.T) {
	yes := []string{"/", "/*", "/etc", "/etc/", "/etc/*", "/usr/", "/home", "/home/*", "~", "~/", "$HOME", "${HOME}/*"}
	for _, s := range yes {
		if !isRootOrSystemTarget(s) {
			t.Errorf("isRootOrSystemTarget(%q) = false, want true", s)
		}
	}
	no := []string{"/etc/nginx", "/home/alice/project", "/var/log/nginx/error.log", "/tmp/x", "relative/path", ""}
	for _, s := range no {
		if isRootOrSystemTarget(s) {
			t.Errorf("isRootOrSystemTarget(%q) = true, want false", s)
		}
	}
}
