using Avalonia;
using Avalonia.Controls;
using Avalonia.Media;
using Avalonia.Media.Immutable;
using Avalonia.VisualTree;

namespace Argus.Desktop.Controls;

public enum Beat
{
    None,
    Waking,
    Well,
}

/// <summary>
/// How something is, on the screen of a heart monitor: a flat line while it is down, beats that grow while it is being
/// started, and strong green ones once it is well. The phone app has the same (Pulse.kt).
/// </summary>
public sealed class Pulse : Control
{
    const double Wide = 84,
        High = 28,
        Middle = 16,
        Run = 1.5; // seconds from one end to the other
    const int Beats = 2,
        Points = 169;
    const double Edge = 5; // so that nothing is cut off at the ends

    readonly Frames frames;
    readonly double[] line = new double[Points];
    Beat beat = Beat.None;
    string level = "down";
    Color from = Palette.RedColor,
        now = Palette.RedColor;
    double mix = 1,
        at = 1,
        strength,
        moving; // where the dot is, how strong the beats are, and whether the old line fades before it
    double left; // how much is still to be drawn once the heart stops

    public Pulse()
    {
        (Width, Height) = (Wide, High);
        frames = new Frames(Step);
    }

    public void Show(string level, Beat beat)
    {
        if (level == this.level && beat == this.beat)
            return;
        (from, mix, this.level, this.beat) = (now, 0, level, beat);
        left = 1;
        Go();
    }

    // Runs only while it can be seen.
    void Go()
    {
        if (IsVisible && Motion.Allowed && this.IsAttachedToVisualTree() && (beat != Beat.None || left > 0))
            frames.Start();
        else
            Rest();
        InvalidateVisual();
    }

    Color Wanted => beat == Beat.Well ? Palette.GreenColor : Palette.ColorFor(level);

    double Strongest =>
        beat switch
        {
            Beat.Waking => 0.75,
            Beat.Well => 1,
            _ => 0,
        };

    // All of it as it is, without anything that moves.
    void Rest()
    {
        frames.Stop();
        (mix, now, at, left, moving, strength) = (1, Wanted, 1, 0, 0, Strongest);
        for (var i = 0; i < Points; i++)
            line[i] = strength * Heart(i);
    }

    protected override void OnAttachedToVisualTree(VisualTreeAttachmentEventArgs e)
    {
        base.OnAttachedToVisualTree(e);
        Rest();
        Go();
    }

    protected override void OnDetachedFromVisualTree(VisualTreeAttachmentEventArgs e)
    {
        base.OnDetachedFromVisualTree(e);
        Rest();
    }

    protected override void OnPropertyChanged(AvaloniaPropertyChangedEventArgs e)
    {
        base.OnPropertyChanged(e);
        if (e.Property == IsVisibleProperty)
            Go();
    }

    // Runs only while the heart beats, and until the rest of the line is flat.
    bool Step(double passed)
    {
        mix = Math.Min(1, mix + passed * 4);
        now = Eye.Blend(from, Wanted, mix);
        var beats = beat != Beat.None;
        strength += (Strongest - strength) * (1 - Math.Exp(-passed * (beat == Beat.Waking ? 0.55 : 6)));
        moving += ((beats || left > 0 ? 1 : 0) - moving) * (1 - Math.Exp(-passed * 7));
        if (beats || left > 0)
        {
            var before = (int)Math.Ceiling(at * (Points - 1));
            at += passed / Run;
            if (!beats)
                left -= passed / Run;
            for (var i = before; i <= Math.Min(Points - 1, at * (Points - 1)); i++)
                line[i] = beats ? strength * Heart(i) : 0;
            if (at >= 1)
            {
                at = beats || left > 0 ? at - 1 : 1;
                for (var i = 0; at < 1 && i <= at * (Points - 1); i++)
                    line[i] = beats ? strength * Heart(i) : 0;
            }
        }
        InvalidateVisual();
        if (beats || left > 0 || mix < 1 || moving > 0.02)
            return true;
        Rest();
        return false;
    }

    // The trace of one point, up to 1.
    static double Heart(int point)
    {
        var t = (point / (double)(Points - 1) * Beats) % 1;
        return t switch
        {
            < 0.34 or >= 0.86 => 0,
            < 0.40 => -0.16 * (t - 0.34) / 0.06,
            < 0.47 => -0.16 + 1.16 * (t - 0.40) / 0.07,
            < 0.55 => 1 - 1.42 * (t - 0.47) / 0.08,
            < 0.60 => -0.42 * (0.60 - t) / 0.05,
            < 0.66 => 0,
            _ => 0.22 * Math.Sin(Math.PI * (t - 0.66) / 0.20),
        };
    }

    static Avalonia.Point On(double point, double value) => new(Edge + point / (Points - 1) * (Wide - 2 * Edge), Middle - value * 12);

    static Color Clear(Color c, double alpha) => Color.FromArgb((byte)(255 * alpha), c.R, c.G, c.B);

    public override void Render(DrawingContext c)
    {
        var head = Math.Clamp(at, 0, 1);
        var g = new StreamGeometry();
        using (var x = g.Open())
        {
            x.BeginFigure(On(0, line[0]), false);
            for (var i = 1; i < Points; i++)
                x.LineTo(On(i, line[i]));
            x.EndFigure(false);
        }
        // The longer ago it was drawn, the fainter it is, and right before the dot there is nothing.
        ImmutableGradientStop Stop(double where, double age) => new(Math.Clamp(where, 0, 1), Clear(now, 1 - moving * Math.Min(1, age * 1.15)));
        var ink = new ImmutableLinearGradientBrush(
            [Stop(0, head), Stop(head, 0), Stop(head + 0.001, 1), Stop(head + 0.13, 0.87), Stop(1, head)],
            startPoint: new RelativePoint(On(0, 0), RelativeUnit.Absolute),
            endPoint: new RelativePoint(On(Points - 1, 0), RelativeUnit.Absolute)
        );
        c.DrawGeometry(null, new ImmutablePen(ink, 1.8, lineCap: PenLineCap.Round, lineJoin: PenLineJoin.Round), g);

        var dot = On(head * (Points - 1), line[(int)Math.Round(head * (Points - 1))]);
        c.DrawEllipse(new ImmutableSolidColorBrush(Clear(now, 0.28)), null, dot, 4.6, 4.6);
        c.DrawEllipse(new ImmutableSolidColorBrush(Eye.Blend(now, Colors.White, 0.35 * moving)), null, dot, 2.1, 2.1);
    }
}
