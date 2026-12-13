"""Versions of the demo's own inputs, recorded in the published manifest.

Whole numbers, as strings. Bump one to publish new media for a release that is
already shown. Media built by a higher version is never replaced by a lower
one, which keeps a re-run of an old workflow run from undoing a newer drawing.

Never lower one, and do not revert a bump: while main carries a lower version
than the published media, every run skips. To undo a change, change the code
back and bump again.
"""

# The example repository and the sequence of commands captured from it.
FIXTURE_VERSION = "1"

# The drawing: layout, colours, fonts, timing and editorial captions.
RENDERER_VERSION = "1"
