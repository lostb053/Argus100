using System.Globalization;
using Avalonia;
using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Media;
using Avalonia.Media.Immutable;

namespace Argus.Desktop.Controls;

/// <summary>CPU and memory over time. Pointing at it shows the numbers of that moment.</summary>
public sealed class Chart : Control
{
    sealed class Paint
    {
        public readonly IPen Grid = new ImmutablePen(Palette.Hairline, 1),
            CpuPen = new ImmutablePen(Palette.Sky, 1.6),
            MemoryPen = new ImmutablePen(Palette.Green, 1.6),
            Marker = new ImmutablePen(Palette.HairlineStrong, 1);
        public readonly IBrush CpuFill = Fade(Palette.SkyColor),
            MemoryFill = Fade(Palette.GreenColor);
    }

    static readonly PerLook<Paint> Paints = new(() => new Paint());

    IReadOnlyList<Point> points = [];
    long from,
        to,
        step = 1;
    long? then; // the time that is looked back at
    double? pointed;

    public Chart()
    {
        ClipToBounds = false;
        Focusable = false;
    }

    static ImmutableLinearGradientBrush Fade(Color c) =>
        new(
            [new ImmutableGradientStop(0, Color.FromArgb(56, c.R, c.G, c.B)), new ImmutableGradientStop(1, Color.FromArgb(0, c.R, c.G, c.B))],
            startPoint: new RelativePoint(0, 0, RelativeUnit.Relative),
            endPoint: new RelativePoint(0, 1, RelativeUnit.Relative)
        );

    /// <param name="at">A time to mark, with everything after it dimmed.</param>
    public void Show(History history, string host, long? at = null)
    {
        (from, to, step, then) = (history.From.ToUnixTimeSeconds(), history.To.ToUnixTimeSeconds(), Math.Max(1, history.StepSec), at);
        points = history.Hosts.FirstOrDefault(h => h.Name == host)?.Points ?? [];
        InvalidateVisual();
    }

    protected override void OnPointerMoved(PointerEventArgs e)
    {
        base.OnPointerMoved(e);
        pointed = e.GetPosition(this).X;
        InvalidateVisual();
    }

    protected override void OnPointerExited(PointerEventArgs e)
    {
        base.OnPointerExited(e);
        pointed = null;
        InvalidateVisual();
    }

    double X(double at) => Math.Clamp((at - from) / (to - from), 0, 1) * Bounds.Width;

    double X(Point p) => X(p.At + step / 2.0);

    double Y(double percent) => (1 - Math.Clamp(percent, 0, 100) / 100) * (Bounds.Height - 2) + 1;

    public override void Render(DrawingContext c)
    {
        var (w, h) = (Bounds.Width, Bounds.Height);
        c.FillRectangle(Brushes.Transparent, new Rect(0, 0, w, h)); // so all of it notices the pointer
        foreach (var line in (double[])[0, 50, 100])
            c.DrawLine(Paints.Value.Grid, new(0, Math.Round(Y(line)) + 0.5), new(w, Math.Round(Y(line)) + 0.5));
        if (points.Count == 0)
        {
            var text = Label("The chart fills up while the agent runs", Palette.InkTertiary);
            c.DrawText(text, new((w - text.Width) / 2, (h - text.Height) / 2));
            return;
        }
        if (then is { } t)
        {
            var now = X(t);
            using (c.PushClip(new Rect(0, 0, now, h)))
                Both(c);
            using (c.PushClip(new Rect(now, 0, w - now, h)))
            using (c.PushOpacity(0.25))
                Both(c);
            c.DrawLine(Paints.Value.Marker, new(now, 0), new(now, h));
        }
        else
            Both(c);
        if (pointed is { } x)
            Point(c, points.MinBy(p => Math.Abs(X(p) - x))!);
    }

    void Both(DrawingContext c)
    {
        Series(c, p => p.Memory, Paints.Value.MemoryPen, Paints.Value.MemoryFill);
        Series(c, p => p.Cpu, Paints.Value.CpuPen, Paints.Value.CpuFill);
    }

    void Series(DrawingContext c, Func<Point, double> value, IPen pen, IBrush fill)
    {
        var start = 0;
        for (var i = 1; i <= points.Count; i++)
        {
            // A gap means the agent did not run then.
            if (i < points.Count && points[i].At - points[i - 1].At <= step * 3)
                continue;
            if (i - start == 1)
                c.DrawEllipse(pen.Brush, null, new(X(points[start]), Y(value(points[start]))), 1.5, 1.5);
            else
            {
                c.DrawGeometry(fill, null, Shape(start, i, value, true));
                c.DrawGeometry(null, pen, Shape(start, i, value, false));
            }
            start = i;
        }
    }

    StreamGeometry Shape(int start, int end, Func<Point, double> value, bool filled)
    {
        var shape = new StreamGeometry();
        using var g = shape.Open();
        g.BeginFigure(filled ? new(X(points[start]), Bounds.Height) : new(X(points[start]), Y(value(points[start]))), filled);
        for (var i = start; i < end; i++)
            g.LineTo(new(X(points[i]), Y(value(points[i]))));
        if (filled)
            g.LineTo(new(X(points[end - 1]), Bounds.Height));
        g.EndFigure(filled);
        return shape;
    }

    void Point(DrawingContext c, Point p)
    {
        var x = X(p);
        c.DrawLine(Paints.Value.Marker, new(x, 0), new(x, Bounds.Height));
        c.DrawEllipse(Palette.Sky, null, new(x, Y(p.Cpu)), 3, 3);
        c.DrawEllipse(Palette.Green, null, new(x, Y(p.Memory)), 3, 3);
        var at = DateTimeOffset.FromUnixTimeSeconds(p.At).ToLocalTime();
        var text = Label(
            $"{(to - from > 90000 ? at.ToString("ddd HH:mm", CultureInfo.CurrentCulture) : at.ToString("HH:mm", CultureInfo.CurrentCulture))}   CPU {Text.Percent(p.Cpu)}   RAM {Text.Percent(p.Memory)}",
            Palette.Ink
        );
        var box = new Rect(
            Math.Clamp(x - text.Width / 2 - 8, 0, Math.Max(0, Bounds.Width - text.Width - 16)),
            -text.Height - 12,
            text.Width + 16,
            text.Height + 8
        );
        c.DrawRectangle(Palette.Surface3, Paints.Value.Marker, box, 6, 6);
        c.DrawText(text, new(box.X + 8, box.Y + 4));
    }

    static FormattedText Label(string s, IBrush brush) =>
        new(s, CultureInfo.CurrentCulture, FlowDirection.LeftToRight, new Typeface("fonts:Inter#Inter"), 12, brush);
}
