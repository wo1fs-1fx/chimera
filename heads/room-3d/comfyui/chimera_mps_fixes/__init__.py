"""Chimera's fixes for PyTorch on Apple's GPU (MPS), for the Heads that make 3D models with TRELLIS.2 and Pixal3D in
ComfyUI (trellis-3d and room-3d). Chimera puts this into its own ComfyUI on a Mac; room-3d's install.sh puts it into one
of the person's own.

3D convolutions. On the Mac Studio (macOS 26.2, torch 2.14.1 and 2.15.0), torch.nn.functional.conv3d on MPS gives wrong
results unless its input has exactly 64 channels (checked against the processor, Dec 4 2026: 8, 128 and 512 channels all
wrong, by as much as the output itself). TRELLIS.2's structure decoder is dense 3D convolutions, so it found no voxels at
all ("Trellis2 coords can't be empty"). Here every conv3d on an MPS tensor runs on the processor in float32 and its
result goes back to the GPU in its own type; it's a few convolutions per object.

Counting. torch.bincount on MPS is right, but adds the numbers of one bin up one by one: 400,000 of the same number took
6.9 seconds (Dec 22 2026), against 0.01 on the processor. ComfyUI's TRELLIS.2 counts each step's millions of voxels per
object, and there's one object, so they're all in one bin: of the 10 minutes a model took, 5 were this. It's counted on
the processor here, with the same result.

Everything else stays on the GPU. The node it registers does nothing: the Heads' probes look for it to know this is loaded.
"""
import logging

import torch
import torch.nn.functional as F

_conv3d = F.conv3d
_bincount = torch.bincount


def _conv3d_on_cpu(input, weight, bias=None, stride=1, padding=0, dilation=1, groups=1):
    if input.device.type != "mps":
        return _conv3d(input, weight, bias, stride, padding, dilation, groups)
    out = _conv3d(input.to("cpu", torch.float32), weight.to("cpu", torch.float32),
                  None if bias is None else bias.to("cpu", torch.float32), stride, padding, dilation, groups)
    return out.to(input.device, input.dtype)


def _bincount_on_cpu(input, weights=None, minlength=0):
    if input.device.type != "mps":
        return _bincount(input, weights, minlength)
    return _bincount(input.cpu(), None if weights is None else weights.cpu(), minlength).to(input.device)


if torch.backends.mps.is_available():
    F.conv3d = _conv3d_on_cpu
    torch.bincount = _bincount_on_cpu
    logging.info("chimera_mps_fixes: 3D convolutions and counting on MPS run on the processor")


class ChimeraMPSConv3dFix:
    """Does nothing; its presence says the MPS fixes are loaded."""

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
