using Avalonia;
using Avalonia.Controls;
using Avalonia.Media;
using Avalonia.Media.Immutable;

namespace Argus.Desktop.Controls;

/// <summary>
/// A check as a small picture. A login is a padlock that springs open once nobody has to log in any more. A backup is a
/// box in a ring that fills up until the next one is due, and each new one drops in. It knocks while the agent looks.
/// </summary>
public sealed class CheckBadge : Control
{
    const double Side = 60,
        Radius = 21,
        Knocks = 1.15,
        Falls = 0.8;
    static readonly Avalonia.Point Middle = new(Side / 2, Side / 2),
        Hinge = new(25, 28.5);
    static readonly Geometry Shackle = Geometry.Parse("M25,28.5V24.5A5,5 0 0 1 35,24.5V28.5"),
        Box = Geometry.Parse("M22.5,27.5V37A2,2 0 0 0 24.5,39H35.5A2,2 0 0 0 37.5,37V27.5M27.5,32H32.5");

    readonly Frames frames;
    string level = "unknown";
    bool backup,
        busy,
        shown;
    DateTimeOffset? newest;

    // What is drawn follows what is so.
    Color from = Palette.GreyColor,
        now = Palette.GreyColor;
    double mix = 1,
        turned,
        ring,
        wantedRing = 1,
        open = 1,
        speed,
        knock = Knocks,
        fall = 1;

    public CheckBadge() => frames = new Frames(Step);

    /// <summary>Knocks at the door, or looks around for a file, until it is told to stop.</summary>
    public bool Busy
    {
        set
        {
            busy = value;
            if (!busy || !Motion.Allowed)
                return;
            if (knock >= Knocks)
                knock = 0;
            frames.Start();
        }
    }

    public void Show(Check c, DateTimeOffset at) =>
        Show(c.Kind, c.Level, c.Newest is { } file ? (at - file.Modified).TotalHours / Math.Max(1, c.Hours) : 0, c.Newest?.Modified);

    /// <param name="share">How much of the time until the next backup is over.</param>
    /// <param name="file">When the newest file is from. A newer one drops in.</param>
    public void Show(string kind, string level, double share = 0, DateTimeOffset? file = null)
    {
        backup = kind == "backup";
        if (!shown)
            turned = backup ? 1 : 0;
        if (level != this.level)
            (this.level, from, mix) = (level, now, 0);
        wantedRing = backup ? Math.Clamp(share, 0, 1) : 1;
        if (shown && file is not null && (newest is null || file > newest))
            fall = 0;
        (newest, shown) = (file, true);
        if (Motion.Allowed)
            frames.Start();
        else
            Arrive();
        InvalidateVisual();
    }

    bool Open => !backup && level == "crit";

    void Arrive() => (mix, now, turned, ring, open, speed, knock, fall) = (1, Palette.ColorFor(level), backup ? 1 : 0, wantedRing, Open ? 1 : 0, 0, Knocks, 1);

    protected override void OnAttachedToVisualTree(VisualTreeAttachmentEventArgs e)
    {
        base.OnAttachedToVisualTree(e);
        // The lock snaps shut and the ring runs up whenever the page is opened.
        (ring, open, speed, turned) = (0, 1, 0, backup ? 1 : 0);
        if (Motion.Allowed)
            frames.Start();
        else
            Arrive();
    }

    protected override void OnDetachedFromVisualTree(VisualTreeAttachmentEventArgs e)
    {
        base.OnDetachedFromVisualTree(e);
        frames.Stop();
    }

    // Runs only while something moves.
    bool Step(double passed)
    {
        double Near(double pace) => 1 - Math.Exp(-passed * pace);
        ring += (wantedRing - ring) * Near(6);
        turned += ((backup ? 1 : 0) - turned) * Near(12);
        mix = Math.Min(1, mix + passed * 3);
        now = Eye.Blend(from, Palette.ColorFor(level), mix);
        double to = Open ? 1 : 0;
        speed += ((to - open) * 260 - speed * 15) * passed; // a spring
        open += speed * passed;
        fall = Math.Min(1, fall + passed / Falls);
        if (busy || knock < Knocks)
            knock += passed;
        if (busy)
            knock %= Knocks; // it always finishes the last one
        InvalidateVisual();
        if (
            busy
            || knock < Knocks
            || mix < 1
            || fall < 1
            || Math.Abs(wantedRing - ring) > 0.002
            || Math.Abs((backup ? 1 : 0) - turned) > 0.01
            || Math.Abs(to - open) + Math.Abs(speed) > 0.01
        )
            return true;
        Arrive();
        return false;
    }

    static Avalonia.Point On(double degrees, double radius) =>
        Middle + new Vector(Math.Sin(degrees * Math.PI / 180), -Math.Cos(degrees * Math.PI / 180)) * radius;

    // Clockwise from the top.
    static void Arc(DrawingContext c, IPen pen, double start, double sweep)
    {
        if (sweep >= 359)
        {
            c.DrawEllipse(null, pen, Middle, Radius, Radius);
            return;
        }
        if (sweep < 1)
            return;
        var g = new StreamGeometry();
        using (var x = g.Open())
        {
            x.BeginFigure(On(start, Radius), false);
            x.ArcTo(On(start + sweep, Radius), new Size(Radius, Radius), 0, sweep > 180, SweepDirection.Clockwise);
            x.EndFigure(false);
        }
        c.DrawGeometry(null, pen, g);
    }

    static ImmutablePen Pen(Color colour, double width) =>
        new(new ImmutableSolidColorBrush(colour), width, lineCap: PenLineCap.Round, lineJoin: PenLineJoin.Round);

    static Color Clear(Color c, double alpha) => Color.FromArgb((byte)(255 * Math.Clamp(alpha, 0, 1)), c.R, c.G, c.B);

    public override void Render(DrawingContext c)
    {
        var scale = Math.Min(Bounds.Width, Bounds.Height) / Side;
        if (scale <= 0)
            return;
        using var _ = c.PushTransform(
            Matrix.CreateScale(scale, scale) * Matrix.CreateTranslation((Bounds.Width - Side * scale) / 2, (Bounds.Height - Side * scale) / 2)
        );
        var glow = new ImmutableRadialGradientBrush([new ImmutableGradientStop(0, Clear(now, 0.16)), new ImmutableGradientStop(1, Clear(now, 0))], radius: 0.5);
        c.DrawEllipse(glow, null, Middle, Side / 2, Side / 2);
        c.DrawEllipse(null, new ImmutablePen(Palette.Surface3, 3), Middle, Radius, Radius);
        // Next to the shackle, the ring gives way with it.
        var gap = 80 * Math.Clamp(open, 0, 1) * (1 - turned);
        Arc(c, Pen(now, 3), gap, 360 * ring - gap);
        if (turned > 0.5 && ring is > 0.02 and < 0.99)
            c.DrawEllipse(Palette.Ink, null, On(360 * ring, Radius), 1.9, 1.9);

        if (knock < Knocks && turned < 0.5)
            Ripple(c);
        else if (knock < Knocks)
            Arc(c, Pen(Clear(Colors.White, 0.75 * Math.Sin(Math.PI * knock / Knocks)), 3), 360 * knock / Knocks - 30, 60);

        var line = Pen(now, 2);
        var inside = new ImmutableSolidColorBrush(Eye.Blend(now, Palette.CanvasColor, 0.8));
        if (turned < 0.98)
            using (Turned(c, 1 - turned))
                Lock(c, line, inside);
        if (turned > 0.02)
            using (Turned(c, turned))
                Archive(c, line, inside);
    }

    // One picture makes room for the other.
    static Both Turned(DrawingContext c, double share)
    {
        var size = 0.7 + 0.3 * share;
        return new(
            c.PushOpacity(share),
            c.PushTransform(Matrix.CreateTranslation(-Middle.X, -Middle.Y) * Matrix.CreateScale(size, size) * Matrix.CreateTranslation(Middle.X, Middle.Y))
        );
    }

    readonly record struct Both(DrawingContext.PushedState First, DrawingContext.PushedState Second) : IDisposable
    {
        public void Dispose()
        {
            Second.Dispose();
            First.Dispose();
        }
    }

    // Two knocks, and a pause.
    void Ripple(DrawingContext c)
    {
        foreach (var at in (ReadOnlySpan<double>)[0, 0.2])
        {
            var age = (knock - at) / 0.6;
            if (age is <= 0 or >= 1)
                continue;
            var far = 1 - (1 - age) * (1 - age);
            c.DrawEllipse(null, Pen(Clear(now, 0.55 * (1 - age)), 1.5), Middle, Radius + 2 + 7 * far, Radius + 2 + 7 * far);
        }
    }

    void Lock(DrawingContext c, IPen line, IBrush inside)
    {
        using (
            c.PushTransform(
                Matrix.CreateTranslation(-Hinge.X, -Hinge.Y) * Matrix.CreateRotation(-0.6 * open) * Matrix.CreateTranslation(Hinge.X, Hinge.Y - 1.5 * open)
            )
        )
            c.DrawGeometry(null, line, Shackle);
        c.DrawRectangle(inside, line, new Rect(21.5, 28.5, 17, 12), 3, 3);
        c.DrawEllipse(new ImmutableSolidColorBrush(now), null, new Avalonia.Point(30, 34.5), 1.8, 1.8);
    }

    void Archive(DrawingContext c, IPen line, IBrush inside)
    {
        var lid = fall < 1 ? 3.5 * Math.Sin(Math.PI * Math.Min(1, fall * 1.15)) : 0;
        c.DrawGeometry(inside, line, Box);
        if (fall is > 0 and < 0.75)
        {
            var y = 4 + 22 * (fall / 0.75) * (fall / 0.75);
            c.DrawRectangle(
                new ImmutableSolidColorBrush(Clear(Colors.White, Math.Min(1, fall * 6) * Math.Min(1, (0.75 - fall) * 8))),
                null,
                new Rect(27, y - 4, 6, 7.5),
                1.2,
                1.2
            );
        }
        c.DrawRectangle(inside, line, new Rect(20.5, 21.5 - lid, 19, 6), 1.8, 1.8);
    }
}
