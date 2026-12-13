"""render.py and build.py: the media itself, failure and recovery."""

from __future__ import annotations

import copy
import hashlib
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from PIL import Image, ImageChops

import support
import build
import publish
import render


def luminance(color: str) -> float:
    channels = []
    for i in (1, 3, 5):
        value = int(color[i:i + 2], 16) / 255
        channels.append(value / 12.92 if value <= 0.03928 else ((value + 0.055) / 1.055) ** 2.4)
    return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2]


def contrast(a: str, b: str) -> float:
    high, low = sorted((luminance(a), luminance(b)), reverse=True)
    return (high + 0.05) / (low + 0.05)


class RecordedRender(unittest.TestCase):
    """Drawn from a capture recorded from the real v0.5.0 binary."""

    @classmethod
    def setUpClass(cls) -> None:
        cls.data = support.recorded_capture()
        cls.frames, cls.stills = render.build_frames(cls.data, show_version=True)
        cls.tmp = tempfile.TemporaryDirectory()
        cls.gif = Path(cls.tmp.name) / "demo.gif"
        render.write_gif(cls.frames, cls.gif)

    @classmethod
    def tearDownClass(cls) -> None:
        cls.tmp.cleanup()

    def test_timeline(self) -> None:
        durations = [duration for _, duration in self.frames]
        self.assertEqual(len(self.stills), 5)
        self.assertEqual(durations[0], render.HOLD_MS, "the loop must open on a complete, held scene")
        self.assertEqual(durations[-1], render.FINAL_HOLD_MS, "the loop must end on a held scene")
        self.assertGreaterEqual(render.FINAL_HOLD_MS, 3000)
        self.assertGreaterEqual(render.HOLD_MS, 2500)
        self.assertLessEqual(render.HOLD_MS, 3000)
        self.assertTrue(13_000 <= sum(durations) <= 15_500, sum(durations))
        self.assertTrue(all(duration >= 20 for duration in durations), "browsers slow down frames under 20 ms")

    def test_gif_decodes_loops_and_fits(self) -> None:
        facts = render.check_gif(self.gif, self.frames)
        self.assertEqual(facts["loop"], 0)
        self.assertLessEqual(facts["bytes"], 1_000_000)
        with Image.open(self.gif) as gif:
            self.assertEqual(gif.format, "GIF")
            self.assertEqual(gif.size, (1280, 640))
            self.assertEqual(gif.n_frames, len(self.frames))
            self.assertEqual([self._duration(gif, i) for i in range(gif.n_frames)],
                             [duration for _, duration in self.frames])

    @staticmethod
    def _duration(gif: Image.Image, index: int) -> int:
        gif.seek(index)
        return gif.info["duration"]

    def test_decoded_first_and_last_frames_match_the_stills(self) -> None:
        with Image.open(self.gif) as gif:
            for index, still in ((0, self.stills[0]), (gif.n_frames - 1, self.stills[-1])):
                gif.seek(index)
                worst = ImageChops.difference(gif.convert("RGB"), still).convert("L").getextrema()[1]
                self.assertLessEqual(worst, 48)

    def test_rendering_is_repeatable(self) -> None:
        frames, _ = render.build_frames(self.data, show_version=True)
        again = Path(self.tmp.name) / "again.gif"
        render.write_gif(frames, again)
        self.assertEqual(hashlib.sha256(again.read_bytes()).digest(), hashlib.sha256(self.gif.read_bytes()).digest())

    def test_evergreen_differs_only_by_the_version(self) -> None:
        _, evergreen = render.build_frames(self.data, show_version=False)
        for with_version, without in zip(self.stills, evergreen):
            left, top, right, bottom = ImageChops.difference(with_version, without).getbbox()
            self.assertGreater(left, 1000)
            self.assertLess(bottom, 90)

    def test_legibility(self) -> None:
        # Colours: WCAG AA for the text people must read, on both surfaces.
        for color in (render.TEXT, render.SOFT, render.MINT, render.CORAL, render.BLUE):
            for surface in (render.BACKGROUND, render.PANEL):
                self.assertGreaterEqual(contrast(color, surface), 4.5, (color, surface))
        self.assertGreaterEqual(contrast(render.MUTED, render.PANEL), 3.0)
        # Sizes: primary text stays at or above 7.5 px in a 358 px wide image.
        self.assertGreaterEqual(min(render.PRIMARY_SIZES.values()) * 358 / render.WIDTH, 7.5)
        # The status is stated in words in every scene, not by colour alone.
        for scene in self.data["scenes"]:
            self.assertRegex(render.COPY[scene["id"]][1], r"[A-Za-z]{4,}")

    def test_output_that_cannot_be_drawn_faithfully_is_refused(self) -> None:
        too_long = copy.deepcopy(self.data)
        too_long["scenes"][0]["display"]["finding"][0] = "x" * 200
        with self.assertRaisesRegex(render.RenderError, "does not fit"):
            render.build_frames(too_long, show_version=True)
        no_glyph = copy.deepcopy(self.data)
        no_glyph["scenes"][4]["display"]["result"] = "検査 No findings."
        with self.assertRaisesRegex(render.RenderError, "no glyph"):
            render.build_frames(no_glyph, show_version=True)
        reordered = copy.deepcopy(self.data)
        reordered["scenes"].reverse()
        with self.assertRaisesRegex(render.RenderError, "five expected scenes"):
            render.build_frames(reordered, show_version=True)

    def test_fonts_are_pinned(self) -> None:
        name, _ = render.FONT_FILES["mono"]
        with mock.patch.dict(render.FONT_FILES, {"mono": (name, "0" * 64)}):
            with self.assertRaisesRegex(render.RenderError, "pinned sha256"):
                render.Fonts()


class SimulatedBuild(unittest.TestCase):
    """build.py end to end with a simulated CLI: failure keeps the last good media."""

    def setUp(self) -> None:
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.out = self.tmp / "out"
        # Encoding the MP4 takes most of a build, so it is done for real once
        # (test_mp4_is_encoded) and stubbed everywhere else in this class.
        if self._testMethodName != "test_mp4_is_encoded":
            stub = mock.patch.object(render, "write_mp4", side_effect=self.stub_mp4)
            stub.start()
            self.addCleanup(stub.stop)

    @staticmethod
    def stub_mp4(frames, target, ffmpeg) -> None:
        target.write_bytes(b"\x00\x00\x00\x20ftypisom simulated %d frames" % len(frames))

    def test_mp4_is_encoded(self) -> None:
        self.assertEqual(self.build(), 0)
        data = (self.out / "demo.mp4").read_bytes()
        self.assertEqual(data[4:8], b"ftyp")
        self.assertGreater(len(data), 20_000)
        self.assertLess(len(data), 2_000_000)

    def build(self, mode: str = "ok", version: str = "0.5.0", variant: str = "release") -> int:
        binary = support.make_fake_cli(self.tmp / f"{mode}-{version}", version, mode)
        return build.main(["--binary", str(binary), "--out", str(self.out), "--variant", variant])

    def hashes(self) -> dict[str, str]:
        return {p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in sorted(self.out.iterdir()) if p.is_file()}

    def test_build_fail_recover(self) -> None:
        self.assertEqual(self.build(), 0)
        good = self.hashes()
        self.assertEqual(sorted(good), ["demo.gif", "demo.mp4", "manifest.json", "transcript.txt"])
        self.assertEqual(len(list((self.out / "stills").iterdir())), 5)

        # Unexpected CLI output: nothing changes.
        self.assertEqual(self.build("extra-finding"), 1)
        self.assertEqual(self.hashes(), good)
        # Renderer failure after a clean capture: nothing changes.
        with mock.patch.object(render, "write_mp4", side_effect=render.RenderError("simulated encoder failure")):
            self.assertEqual(self.build(), 1)
        self.assertEqual(self.hashes(), good)
        self.assertEqual([p.name for p in self.out.iterdir() if p.name.startswith(".")], [], "no staging left behind")

        # Recovery: the same inputs build the same media again.
        self.assertEqual(self.build(), 0)
        self.assertEqual(self.hashes()["demo.gif"], good["demo.gif"])

        # A newer simulated version produces different media.
        self.assertEqual(self.build(version="0.6.0"), 0)
        self.assertNotEqual(self.hashes()["demo.gif"], good["demo.gif"])

    def test_a_failed_first_build_writes_nothing(self) -> None:
        self.assertEqual(self.build("no-annotation"), 1)
        self.assertEqual(list(self.out.iterdir()), [])

    def test_release_media_refuses_a_development_build(self) -> None:
        self.assertEqual(self.build(version="0.5.1-next"), 1)
        self.assertEqual(self.build(version="0.5.1-next", variant="evergreen"), 0)

    def test_media_from_a_local_binary_cannot_be_published(self) -> None:
        self.assertEqual(self.build(), 0)
        incoming = self.tmp / "incoming"
        incoming.mkdir()
        for name in publish.ALLOWED:
            (incoming / name).write_bytes((self.out / name).read_bytes())
        with self.assertRaisesRegex(publish.PublishError, "tag|signature"):
            publish.validate(incoming, "v0.5.0")


if __name__ == "__main__":
    unittest.main()
