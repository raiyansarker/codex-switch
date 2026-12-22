import unittest

from release_version import latest_release, next_version


class ReleaseVersionTest(unittest.TestCase):
    def test_first_release_starts_at_zero_one_zero(self):
        self.assertEqual(next_version(None, ["feat: launch profiles"]), "0.1.0")

    def test_conventional_commit_bumps(self):
        cases = [
            (["fix(ui): restore terminal"], "0.2.4"),
            (["feat: add profiles", "fix: preserve login"], "0.3.0"),
            (["feat: add profiles", "fix(cli)!: remove legacy flags"], "1.0.0"),
            (["feat: swap config\n\nBREAKING CHANGE: use new file"], "1.0.0"),
            (["docs: update setup", "chore(homebrew): update formula"], None),
        ]
        for messages, expected in cases:
            with self.subTest(messages=messages):
                self.assertEqual(next_version((0, 2, 3), messages), expected)

    def test_latest_stable_release_uses_numeric_order(self):
        def release(tag, *, draft=False, prerelease=False):
            return {"tag_name": tag, "draft": draft, "prerelease": prerelease}

        older = release("v0.9.0")
        latest = release("v0.10.0")
        self.assertEqual(
            latest_release(
                [older, latest, release("v1.0.0", draft=True), release("v2.0.0-rc.1", prerelease=True)]
            ),
            ((0, 10, 0), latest),
        )
