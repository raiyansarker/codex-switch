class CodexSwitch < Formula
  desc "Switch ChatGPT accounts in the Codex CLI with one keystroke"
  homepage "https://github.com/raiyansarker/codex-switch"
  url "https://github.com/raiyansarker/codex-switch/releases/download/v0.2.1/codex-switch-0.2.1.tar"
  sha256 "703eb262a1682568ad4a1f5e1fcad14e7a61b0d7149631c74eaa5fe0835d0323"

  depends_on "go" => :build

  def install
    system "go", "build", *std_go_args(output: bin/"cx"), "."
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
