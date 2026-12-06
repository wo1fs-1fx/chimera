"""Chimera's fix for 3D convolution on Apple's GPU (MPS), for the room-3d Head's TRELLIS.2 and Pixal3D.

On the Mac Studio (macOS 26.2, torch 2.14.1 and 2.15.0), torch.nn.functional.conv3d on MPS gives wrong results unless
its input has exactly 64 channels (checked against the processor, Dec 4 2026: 8, 128 and 512 channels all wrong, by
as much as the output itself). TRELLIS.2's structure decoder is dense 3D convolutions, so it found no voxels at all
("Trellis2 coords can't be empty"). Here every conv3d on an MPS tensor runs on the processor in float32 and its
result goes back to the GPU in its own type; everything else stays on the GPU. It's a few convolutions per object.

The node it registers does nothing: run.py's probe looks for it to know this fix is loaded.
"""
import logging

import torch
import torch.nn.functional as F

_conv3d = F.conv3d


def _conv3d_on_cpu(input, weight, bias=None, stride=1, padding=0, dilation=1, groups=1):
    if input.device.type != "mps":
        return _conv3d(input, weight, bias, stride, padding, dilation, groups)
    out = _conv3d(input.to("cpu", torch.float32), weight.to("cpu", torch.float32),
                  None if bias is None else bias.to("cpu", torch.float32), stride, padding, dilation, groups)
    return out.to(input.device, input.dtype)


if torch.backends.mps.is_available():
    F.conv3d = _conv3d_on_cpu
    logging.info("chimera_mps_fixes: 3D convolutions on MPS run on the processor (MPS gets them wrong on this Mac)")


class ChimeraMPSConv3dFix:
    """Does nothing; its presence says the MPS conv3d fix is loaded."""

    @classmethod
    def INPUT_TYPES(cls):
        return {"required": {}}

    RETURN_TYPES = ()
    FUNCTION = "run"
    CATEGORY = "utils"

    def run(self):
        return ()


NODE_CLASS_MAPPINGS = {"ChimeraMPSConv3dFix": ChimeraMPSConv3dFix}
NODE_DISPLAY_NAME_MAPPINGS = {"ChimeraMPSConv3dFix": "Chimera: MPS conv3d fix (loaded)"}
