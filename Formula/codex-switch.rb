class CodexSwitch < Formula
  desc "Switch ChatGPT accounts in the Codex CLI with one keystroke"
  homepage "https://github.com/raiyansarker/codex-switch"
  url "https://github.com/raiyansarker/codex-switch/releases/download/v0.3.0/codex-switch-0.3.0.tar"
  sha256 "902149fc06ebc098ef8448e34c7b1be8e2b84a0eb273453d20a81e507e92cda8"

  depends_on "go" => :build

  def install
    package_path = (buildpath/"cmd/cx").directory? ? "./cmd/cx" : "."
    system "go", "build", *std_go_args(output: bin/"cx", ldflags: "-X main.version=#{version}"), package_path
  end

  test do
    assert_equal "cx #{version}", shell_output("#{bin}/cx --version").strip
    ENV["CODEX_PROFILES_HOME"] = (testpath/"profiles").to_s
    system bin/"cx", "add", "work"
    assert_equal "default\nwork", shell_output("#{bin}/cx list").strip
    system bin/"cx", "delete", "work", "--yes"
    assert_equal "default", shell_output("#{bin}/cx list").strip
  end
end
