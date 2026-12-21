export const RINGS = 24;
const CENTER = 500;

/** A point on contour `ring`, in the 1000 × 1000 viewBox. */
export function point(ring: number, angle: number): [number, number] {
    const radius = 104 + 34 * ring + 1.1 * ring * ring;
    const drift = ring * 0.07;
    const wobble =
        1 +
        0.085 * Math.sin(2 * angle + 0.6 + drift) +
        0.055 * Math.sin(3 * angle + 2.1 - drift) +
        0.022 * Math.sin(5 * angle + 4 + drift);
    return [CENTER + radius * wobble * Math.cos(angle), CENTER + radius * wobble * Math.sin(angle)];
}

export const contours = Array.from({ length: RINGS }, (_, ring) => {
    const points = Array.from({ length: 90 }, (_, i) =>
        point(ring, (i / 90) * 2 * Math.PI)
            .map((n) => n.toFixed(1))
            .join(' '),
    );
    return `M${points.join('L')}Z`;
});
