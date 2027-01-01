using Avalonia;
using Avalonia.Controls;
using Avalonia.Media;

namespace Argus.Desktop.Controls;

/// <summary>A thin bar that shows a percentage, amber from 80 and red from 90.</summary>
public sealed class Meter : Control
{
    double shown;

    public Meter() => Height = 6;

    public double Percent
    {
        get => shown;
        set
        {
            shown = value;
            InvalidateVisual();
        }
    }

    public override void Render(DrawingContext c)
    {
        var r = Bounds.Height / 2;
        c.DrawRectangle(Palette.Surface3, null, new Rect(Bounds.Size), r, r);
        var w = Bounds.Width * Math.Clamp(shown, 0, 100) / 100;
        if (w > 0)
            c.DrawRectangle(Palette.ForPercent(shown), null, new Rect(0, 0, Math.Max(w, Bounds.Height), Bounds.Height), r, r);
    }
}

/// <summary>The last 24 hours of a service, one piece per hour.</summary>
public sealed class UptimeBar : Control
{
    IReadOnlyList<string> hours = [];

    public UptimeBar() => Height = 18;

    /// <param name="levels">How good each hour was, as the agent judges it.</param>
    public void Show(IReadOnlyList<string> levels)
    {
        hours = levels;
        InvalidateVisual();
    }

    public override void Render(DrawingContext c)
    {
        if (hours.Count == 0)
            return;
        const double gap = 2;
        var w = (Bounds.Width - gap * (hours.Count - 1)) / hours.Count;
        if (w <= 0)
            return;
        for (var i = 0; i < hours.Count; i++)
        {
            var brush = hours[i] == "unknown" ? Palette.Surface3 : Palette.ForLevel(hours[i]);
            c.DrawRectangle(brush, null, new Rect(i * (w + gap), 0, w, Bounds.Height), 2, 2);
        }
    }
}
