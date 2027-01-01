using Avalonia;
using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Interactivity;
using Avalonia.Media;
using Avalonia.VisualTree;

namespace Argus.Desktop.Controls;

/// <summary>
/// Lays its children out in as many equal columns as fit, so the space is used
/// at every window size. With <see cref="Reordered"/> set they can be dragged,
/// or moved with Alt and the arrow keys.
/// </summary>
public sealed class Tiles : Panel
{
    const double Slack = 6; // how far a press may wander and still be a click

    Control? held;
    Avalonia.Point pressedAt,
        grabbedAt;
    bool dragging;

    public double MinTile { get; init; } = 300;
    public double Gap { get; init; } = 12;

    /// <summary>Between rows, if it differs.</summary>
    public double? RowGap { get; init; }

    /// <summary>Called with the children in their new order.</summary>
    public Action<IReadOnlyList<Control>>? Reordered { get; init; }
    public bool Dragging => dragging;

    // Hidden ones take no room.
    List<Control> Shown => [.. Children.Where(c => c.IsVisible)];

    int Columns(double width, int count) => Math.Clamp((int)((width + Gap) / (MinTile + Gap)), 1, Math.Max(1, count));

    protected override Size MeasureOverride(Size available)
    {
        var width = double.IsInfinity(available.Width) ? MinTile : available.Width;
        var shown = Shown;
        var columns = Columns(width, shown.Count);
        var tile = (width - Gap * (columns - 1)) / columns;
        double total = 0;
        for (var i = 0; i < shown.Count; i += columns)
        {
            double row = 0;
            for (var j = i; j < Math.Min(i + columns, shown.Count); j++)
            {
                shown[j].Measure(new Size(tile, double.PositiveInfinity));
                row = Math.Max(row, shown[j].DesiredSize.Height);
            }
            total += row + (i > 0 ? RowGap ?? Gap : 0);
        }
        return new Size(width, total);
    }

    protected override Size ArrangeOverride(Size size)
    {
        var shown = Shown;
        var columns = Columns(size.Width, shown.Count);
        var tile = (size.Width - Gap * (columns - 1)) / columns;
        double y = 0;
        for (var i = 0; i < shown.Count; i += columns)
        {
            var row = shown.Skip(i).Take(columns).Max(c => c.DesiredSize.Height);
            for (var j = i; j < Math.Min(i + columns, shown.Count); j++)
                shown[j].Arrange(new Rect((j - i) * (tile + Gap), y, tile, row));
            y += row + (RowGap ?? Gap);
        }
        return size;
    }

    protected override void OnAttachedToVisualTree(VisualTreeAttachmentEventArgs e)
    {
        base.OnAttachedToVisualTree(e);
        if (Reordered is null)
            return;
        AddHandler(PointerPressedEvent, Pressed, RoutingStrategies.Tunnel);
        AddHandler(PointerMovedEvent, Moved, RoutingStrategies.Tunnel);
        AddHandler(PointerReleasedEvent, Released, RoutingStrategies.Tunnel);
        PointerCaptureLost += Lost;
        KeyDown += Key;
    }

    Control? ChildOf(object? source)
    {
        for (var v = source as Visual; v is not null; v = v.GetVisualParent())
            if (v.GetVisualParent() == this)
                return v as Control;
        return null;
    }

    void Pressed(object? sender, PointerPressedEventArgs e)
    {
        if (!e.GetCurrentPoint(this).Properties.IsLeftButtonPressed || Children.Count < 2)
            return;
        held = ChildOf(e.Source);
        pressedAt = e.GetPosition(this);
        grabbedAt = held is null ? default : pressedAt - held.Bounds.Position;
    }

    void Moved(object? sender, PointerEventArgs e)
    {
        if (held is null)
            return;
        var at = e.GetPosition(this);
        if (!dragging)
        {
            if (Math.Abs(at.X - pressedAt.X) + Math.Abs(at.Y - pressedAt.Y) < Slack)
                return;
            dragging = true;
            held.ZIndex = 1;
            held.Opacity = 0.85;
            e.Pointer.Capture(this);
        }
        // The others make room while it moves.
        var over = Children.FirstOrDefault(c => c != held && c.Bounds.Contains(at));
        if (over is not null)
        {
            Children.Move(Children.IndexOf(held), Children.IndexOf(over));
            UpdateLayout();
        }
        var offset = at - grabbedAt - held.Bounds.Position;
        held.RenderTransform = new TranslateTransform(offset.X, offset.Y);
        e.Handled = true;
    }

    void Released(object? sender, PointerReleasedEventArgs e)
    {
        var moved = dragging;
        Drop();
        if (!moved)
            return;
        e.Handled = true; // not a click
        e.Pointer.Capture(null);
        Reordered?.Invoke([.. Children]);
    }

    void Lost(object? sender, PointerCaptureLostEventArgs e)
    {
        if (e.Source == this && dragging)
            Drop();
    }

    void Drop()
    {
        if (held is not null)
        {
            held.RenderTransform = null;
            held.ZIndex = 0;
            held.Opacity = 1;
        }
        (held, dragging) = (null, false);
    }

    void Key(object? sender, KeyEventArgs e)
    {
        if (e.KeyModifiers != KeyModifiers.Alt || ChildOf(e.Source) is not { } child)
            return;
        var step = e.Key switch
        {
            Avalonia.Input.Key.Left or Avalonia.Input.Key.Up => -1,
            Avalonia.Input.Key.Right or Avalonia.Input.Key.Down => 1,
            _ => 0,
        };
        var to = Children.IndexOf(child) + step;
        if (step == 0 || to < 0 || to >= Children.Count)
            return;
        Children.Move(to - step, to);
        e.Handled = true;
        Reordered?.Invoke([.. Children]);
    }
}
