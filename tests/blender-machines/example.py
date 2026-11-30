def build(k):
    # A small forestry forwarder, about 6 m long, 2.4 m wide, 3 m tall.
    # Wheels first: everything else sits on them.
    k.wheels(x=2.0, radius=0.65, width=0.5, spread=1.9)
    k.wheels(x=-1.8, radius=0.65, width=0.5, spread=1.9)
    # Frame between the wheels; its height range covers the axles (z = radius).
    k.block(x0=-2.9, x1=2.9, z0=0.5, z1=0.95, width=1.3, color=k.DARK)
    # Engine hood and cab stand on the frame: z0 = the frame's top.
    k.block(x0=1.8, x1=3.0, z0=0.95, z1=1.7, width=1.4)
    k.cab(x0=0.35, x1=1.8, z0=0.95, height=1.75, width=1.6)
    # Log bunk on the rear frame, with stakes.
    k.block(x0=-2.9, x1=-0.55, z0=0.95, z1=1.08, width=2.2, color=k.DARK)
    for x in (-2.75, -0.7):
        for y in (-1.02, 1.02):
            k.beam(start=(x, y, 1.0), end=(x, y, 1.9), width=0.1, height=0.1)
    # Crane: a column on the frame, a jointed arm reaching back, a ram, a grapple at the end.
    k.block(x0=-0.45, x1=0.25, z0=0.95, z1=2.15, width=0.5, color=k.DARK)
    tip = k.arm(points=[(-0.1, 2.05), (-1.25, 2.95), (-2.4, 2.35)], width=0.2, height=0.28)
    k.hydraulic(start=(-0.3, 0, 1.4), end=(-0.85, 0, 2.64))
    x, z = tip
    k.shape(points=[(x - 0.4, z - 0.6), (x + 0.4, z - 0.6), (x + 0.12, z + 0.05), (x - 0.12, z + 0.05)], width=0.7, color=k.DARK)
