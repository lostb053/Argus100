using Avalonia;
using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Media;
using Avalonia.Media.Immutable;
using Avalonia.Threading;

namespace Argus.Desktop.Controls;

/// <summary>
/// Argus's peacock-feather eye. Its colour is how things are, it looks at the
/// pointer, and it blinks now and then.
/// </summary>
public sealed class Eye : Control
{
    public static readonly StyledProperty<string> LevelProperty = AvaloniaProperty.Register<Eye, string>(nameof(Level), "unknown");

    // The shapes of the launcher icon, in its own coordinates.
    static readonly Geometry Feather = Geometry.Parse("M54,26C72,40 76,56 70,68C65,78 43,78 38,68C32,56 36,40 54,26Z");
    static readonly Geometry Inner = Geometry.Parse("M54,40C64,49 66,58 62,66C59,72 49,72 46,66C42,58 44,49 54,40Z");
    static readonly Geometry Lid = Geometry.Parse("M48,59C50,64 58,64 60,59");
    static readonly Rect Bounds0 = new(26, 24, 56, 56);
    static readonly TimeSpan Frame = TimeSpan.FromMilliseconds(16),
        BlinkFor = TimeSpan.FromMilliseconds(170);

    readonly DispatcherTimer frames;
    readonly DispatcherTimer blinks;
    TopLevel? window;
    Vector look,
        wanted;
    Color from = Palette.GreyColor,
        now = Palette.GreyColor;
    double mix = 1;
    DateTime blinkAt = DateTime.MinValue,
        glanceUntil = DateTime.MinValue;
    bool asleep;
    double shut; // from awake to asleep

    static Eye() => AffectsRender<Eye>(LevelProperty);

    public Eye()
    {
        frames = new DispatcherTimer(Frame, DispatcherPriority.Render, (_, _) => Step()) { IsEnabled = false };
        blinks = new DispatcherTimer(TimeSpan.FromSeconds(5), DispatcherPriority.Background, (_, _) => Blink()) { IsEnabled = false };
        frames.Stop();
        blinks.Stop();
    }

    public string Level
    {
        get => GetValue(LevelProperty);
        set => SetValue(LevelProperty, value);
    }

    /// <summary>Falls asleep, or wakes up.</summary>
    public bool Asleep
    {
        set
        {
            if (asleep == value)
                return;
            asleep = value;
            if (Motion.Allowed)
                frames.Start();
            else
                shut = value ? 1 : 0;
            InvalidateVisual();
        }
    }

    protected override void OnPropertyChanged(AvaloniaPropertyChangedEventArgs change)
    {
        base.OnPropertyChanged(change);
        if (change.Property != LevelProperty)
            return;
        (from, mix) = (now, Motion.Allowed ? 0 : 1);
        if (mix >= 1)
            now = Palette.ColorFor(Level);
        else
            frames.Start();
    }

    protected override void OnAttachedToVisualTree(VisualTreeAttachmentEventArgs e)
    {
        base.OnAttachedToVisualTree(e);
        window = TopLevel.GetTopLevel(this);
        if (window is null || !Motion.Allowed)
            return;
        window.PointerMoved += Follow;
        window.PointerExited += Rest;
        blinks.Start();
    }

    protected override void OnDetachedFromVisualTree(VisualTreeAttachmentEventArgs e)
    {
        base.OnDetachedFromVisualTree(e);
        if (window is not null)
        {
            window.PointerMoved -= Follow;
            window.PointerExited -= Rest;
        }
        frames.Stop();
        blinks.Stop();
    }

    void Follow(object? sender, PointerEventArgs e)
    {
        if (DateTime.UtcNow >= glanceUntil)
            LookAt(e.GetPosition(this));
    }

    /// <summary>Looks at something for a moment, whatever the pointer does.</summary>
    public void Glance(Avalonia.Point at)
    {
        if (!Motion.Allowed)
            return;
        LookAt(at);
        glanceUntil = DateTime.UtcNow + TimeSpan.FromSeconds(1.6);
    }

    void LookAt(Avalonia.Point at)
    {
        var to = at - new Avalonia.Point(Bounds.Width / 2, Bounds.Height * 0.64);
        var far = Math.Sqrt(to.X * to.X + to.Y * to.Y);
        wanted = far < 1 ? default : new Vector(to.X / far, to.Y / far) * Math.Min(1, far / 160) * 3.2;
        frames.Start();
    }

    void Rest(object? sender, PointerEventArgs e)
    {
        wanted = default;
        frames.Start();
    }

    void Blink()
    {
        blinkAt = DateTime.UtcNow;
        blinks.Interval = TimeSpan.FromSeconds(4 + Random.Shared.NextDouble() * 6);
        frames.Start();
    }

    // Runs only while something moves.
    void Step()
    {
        look += (wanted - look) * 0.18;
        if (mix < 1)
        {
            mix = Math.Min(1, mix + 0.04);
            now = Blend(from, Palette.ColorFor(Level), mix);
        }
        shut = Math.Clamp(shut + (asleep ? 0.06 : -0.1), 0, 1);
        InvalidateVisual();
        var still = Math.Abs(wanted.X - look.X) + Math.Abs(wanted.Y - look.Y) < 0.02 && shut == (asleep ? 1 : 0);
        if (still && mix >= 1 && DateTime.UtcNow - blinkAt > BlinkFor)
            frames.Stop();
    }

    internal static Color Blend(Color a, Color b, double t) =>
        Color.FromRgb((byte)(a.R + (b.R - a.R) * t), (byte)(a.G + (b.G - a.G) * t), (byte)(a.B + (b.B - a.B) * t));

    public override void Render(DrawingContext c)
    {
        var scale = Math.Min(Bounds.Width / Bounds0.Width, Bounds.Height / Bounds0.Height);
        if (scale <= 0)
            return;
        if (mix >= 1)
            now = Palette.ColorFor(Level);
        var tip = now == Palette.GreenColor ? Palette.SkyColor : Blend(now, Colors.White, 0.25);
        using var _ = c.PushTransform(
            Matrix.CreateTranslation(-Bounds0.X, -Bounds0.Y)
                * Matrix.CreateScale(scale, scale)
                * Matrix.CreateTranslation((Bounds.Width - Bounds0.Width * scale) / 2, (Bounds.Height - Bounds0.Height * scale) / 2)
        );

        var glow = new ImmutableRadialGradientBrush(
            [new ImmutableGradientStop(0, Color.FromArgb(70, now.R, now.G, now.B)), new ImmutableGradientStop(1, Color.FromArgb(0, now.R, now.G, now.B))],
            radius: 0.5
        );
        c.DrawEllipse(glow, null, new Avalonia.Point(54, 54), 28, 28);
        var fill = new ImmutableLinearGradientBrush(
            [new ImmutableGradientStop(0, tip), new ImmutableGradientStop(1, now)],
            startPoint: new RelativePoint(0.5, 0, RelativeUnit.Relative),
            endPoint: new RelativePoint(0.5, 1, RelativeUnit.Relative)
        );
        c.DrawGeometry(fill, null, Feather);
        c.DrawGeometry(new ImmutableSolidColorBrush(Blend(now, Palette.CanvasColor, 0.78)), null, Inner);

        if (shut >= 1)
        {
            c.DrawGeometry(null, new ImmutablePen(new ImmutableSolidColorBrush(tip), 2, lineCap: PenLineCap.Round), Lid);
            return;
        }
        var since = (DateTime.UtcNow - blinkAt) / BlinkFor;
        var open = (since is >= 0 and < 1 ? Math.Abs(Math.Cos(since * Math.PI)) : 1) * (1 - shut);
        var at = new Avalonia.Point(54, 60) + look;
        c.DrawEllipse(new ImmutableSolidColorBrush(tip), null, at, 7, Math.Max(0.6, 8.5 * open));
        c.DrawEllipse(Palette.Canvas, null, at + look * 0.35 + new Vector(0, 1), 3.6, Math.Max(0.3, 4.4 * open));
        if (open > 0.6)
            c.DrawEllipse(Palette.Ink, null, at + look * 0.35 + new Vector(2, -3), 1.4, 1.4);
    }
}
