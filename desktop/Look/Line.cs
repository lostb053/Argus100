using Avalonia;
using Avalonia.Controls;
using Avalonia.Layout;

namespace Argus.Desktop;

/// <summary>
/// A horizontal StackPanel that stays within its width. The plain one lets its children be
/// as wide as they like, so that a long text runs under whatever comes next to it.
/// </summary>
sealed class Line : StackPanel
{
    const double Least = 24;

    public Line() => Orientation = Orientation.Horizontal;

    protected override Type StyleKeyOverride => typeof(StackPanel);

    protected override Size MeasureOverride(Size availableSize)
    {
        var size = base.MeasureOverride(availableSize);
        var over = size.Width - availableSize.Width;
        if (!(over > 0.5))
            return size;
        // Only texts give way, the longest first. Buttons, badges and signs stay whole.
        foreach (var c in Children.Where(c => c.IsVisible && c is TextBlock or Panel).OrderByDescending(c => c.DesiredSize.Width).ToList())
        {
            var was = c.DesiredSize.Width;
            c.Measure(availableSize.WithWidth(Math.Max(Least, was - over)));
            over -= was - c.DesiredSize.Width;
            if (over <= 0.5)
                break;
        }
        return new Size(availableSize.Width + Math.Max(0, over), Children.Where(c => c.IsVisible).Max(c => c.DesiredSize.Height));
    }
}
