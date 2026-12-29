class CodexSwitch < Formula
  desc "Switch ChatGPT accounts in the Codex CLI with one keystroke"
  homepage "https://github.com/raiyansarker/codex-switch"
  url "https://github.com/raiyansarker/codex-switch/releases/download/v0.1.0/codex-switch-0.1.0.tar"
  sha256 "535af224ac168033c7e7f95ea86a8c6574b2a54c5ba3f21f5804dc756dc52f39"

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
