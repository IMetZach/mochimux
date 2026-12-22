# Copyright (c) 2026 Zach
# SPDX-License-Identifier: MIT

class Mochimux < Formula
  desc "Client/server terminal multiplexer"
  homepage "https://github.com/IMetZach/mochimux"
  license "MIT"
  head "https://github.com/IMetZach/mochimux.git", branch: "main"

  depends_on "go" => :build
  depends_on macos: :ventura

  def install
    ENV["CGO_ENABLED"] = "0"
    ENV["GOTOOLCHAIN"] = "local"
    version_s = (buildpath/"VERSION").read.strip.sub(/\Av/, "")
    commit = Utils.safe_popen_read("git", "rev-parse", "--short=12", "HEAD").strip
    date = Time.now.utc.strftime("%Y-%m-%d")
    ldflags = %W[
      -s -w
      -X github.com/IMetZach/mochimux/internal/version.stamped=#{version_s}
      -X github.com/IMetZach/mochimux/internal/version.commit=#{commit}
      -X github.com/IMetZach/mochimux/internal/version.date=#{date}
    ]
    system "go", "build", "-trimpath", "-ldflags", ldflags.join(" "), "-o", "mochimux", "./cmd/mochimux"
    bin.install "mochimux"
  end

  test do
    output = shell_output("#{bin}/mochimux -V")
    assert_match "mochimux", output
  end
end
