using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Media;
using Avalonia.Media.Immutable;
using Avalonia.Threading;

namespace Argus.Desktop.Controls;

/// <summary>Where the feathers of the tail are. The phone app has the same (Tail.kt).</summary>
public static class Plumage
{
    const double Span = 172;

    // Nine in the innermost, a hundred in all, in units of the icon.
    static readonly (double Radius, int Feathers, double Scale)[] Rings = [(102, 9, 0.60), (152, 14, 0.61), (202, 20, 0.62), (252, 26, 0.63), (302, 31, 0.64)];

    public readonly record struct Place(double Radius, double Angle, double Scale)
    {
        /// <summary>Its eye, seen from where all feathers start. The tail is folded at 0 and open at 1.</summary>
        public Avalonia.Point At(double open = 1)
        {
            var (sin, cos) = Math.SinCos(Angle * open * Math.PI / 180);
            return new(sin * Radius * (1 - 0.045 * Math.Abs(sin)), -cos * Radius * 1.02);
        }
    }

    /// <summary>A hundred places from the inside out, and another ring whenever that is not enough.</summary>
    public static List<Place> Places(int needed)
    {
        var all = new List<Place>();
        for (var ring = 0; ring < Rings.Length || all.Count < needed; ring++)
        {
            var extra = Math.Max(0, ring - Rings.Length + 1);
            var (radius, feathers, scale) = Rings[ring - extra];
            (radius, feathers) = (radius + 50 * extra, feathers + 5 * extra);
            for (var i = 0; i < feathers; i++) all.Add(new(radius, Span * ((i + 0.5) / feathers - 0.5), scale));
        }
        return all;
    }

    /// <summary>The places of the first so many feathers, from left to right: whole rings, and the middle of the last one.</summary>
    public static List<Place> Taken(IReadOnlyList<Place> places, int count) =>
        [.. places.GroupBy(p => p.Radius).SelectMany(ring => ring.OrderBy(p => Math.Abs(p.Angle))).Take(count).OrderBy(p => p.Angle).ThenBy(p => p.Radius)];

    /// <summary>How far the outermost feathers reach.</summary>
    public static double Reach(IReadOnlyList<Place> places) => places[^1].Radius;
}

/// <summary>
/// The hundred eyes of Argus: a feather for each thing that is watched, in the
/// colour of how it is, and grey ones for what may still come.
/// </summary>
public sealed class Tail : Panel
{
    readonly Feathers feathers = new();
    readonly Eye eye = new() { IsHitTestVisible = false };
    readonly Callout callout = new() { IsHitTestVisible = false, IsVisible = false };

    public Tail()
    {
        Children.AddRange([feathers, eye, callout]);
        feathers.Picked += (w, at) =>
        {
            callout.IsVisible = w is not null;
            if (w is null) return;
            callout.Show(w);
            callout.At = at;
            InvalidateMeasure();
        };
    }

    /// <summary>Called when a feather is chosen.</summary>
    public Action<Watched>? Open { set => feathers.Open = value; }

    public string Level { set => eye.Level = value; }

    public void Show(IReadOnlyList<Watched> watched) => feathers.Show(watched);

    protected override Size MeasureOverride(Size available)
    {
        feathers.Measure(available);
        var size = feathers.DesiredSize;
        eye.Measure(size);
        callout.Measure(new Size(Math.Min(300, size.Width), double.PositiveInfinity));
        return size;
    }

    protected override Size ArrangeOverride(Size size)
    {
        feathers.Arrange(new Rect(size));
        var side = feathers.Unit * 112;
        var root = feathers.Root;
        eye.Arrange(new Rect(root.X - side / 2, root.Y - side * 0.72, side, side));
        // Above its feather, or below where there is no room.
        var box = callout.DesiredSize;
        var x = Math.Clamp(callout.At.X - box.Width / 2, 0, Math.Max(0, size.Width - box.Width));
        var y = callout.At.Y - box.Height - 18 * feathers.Unit - 6;
        callout.Arrange(new Rect(new Avalonia.Point(x, y >= 0 ? y : callout.At.Y + 18 * feathers.Unit + 6), box));
        return size;
    }

    sealed class Callout : Border
    {
        readonly TextBlock name = Ui.Label("", "", Palette.Ink), note = Ui.Label("", "small", wrap: true);

        public Callout()
        {
            (Background, BorderBrush, BorderThickness) = (Palette.Surface3, Palette.HairlineStrong, new Thickness(1));
            (CornerRadius, Padding) = (new CornerRadius(8), new Thickness(12, 7));
            Child = Ui.Column(1, name, note);
        }

        public Avalonia.Point At { get; set; }

        public void Show(Watched w)
        {
            name.Text = w.Title;
            note.Text = Text.Capital(w.Note);
            note.Foreground = w.Level is "ok" or "unknown" ? Palette.InkSubtle : Palette.ForLevel(w.Level);
        }
    }

    sealed class Feathers : Control
    {
        static readonly Geometry Shape = Geometry.Parse("M54,26C72,40 76,56 70,68C65,78 43,78 38,68C32,56 36,40 54,26Z");
        static readonly Geometry Inner = Geometry.Parse("M54,40C64,49 66,58 62,66C59,72 49,72 46,66C42,58 44,49 54,40Z");
        static readonly Geometry Lid = Geometry.Parse("M48,59C50,64 58,64 60,59");
        static readonly TimeSpan Unfolding = TimeSpan.FromMilliseconds(900);
        static readonly Avalonia.Point Heart = new(54, 56);

        readonly DispatcherTimer frames;
        IReadOnlyList<Watched> watched = [];
        List<Plumage.Place> places = Plumage.Places(0), taken = [];
        int picked = -1;
        DateTime openedAt;
        double open = 1;

        public event Action<Watched?, Avalonia.Point>? Picked;
        public Action<Watched>? Open { get; set; }
        public double Unit { get; private set; }
        /// <summary>Where all feathers start.</summary>
        public Avalonia.Point Root { get; private set; }

        public Feathers()
        {
            Focusable = true;
            Cursor = new Cursor(StandardCursorType.Hand);
            frames = new DispatcherTimer(TimeSpan.FromMilliseconds(16), DispatcherPriority.Render, (_, _) => Unfold()) { IsEnabled = false };
            frames.Stop();
        }

        public void Show(IReadOnlyList<Watched> now)
        {
            if (watched.SequenceEqual(now)) return;
            if (watched.Count == 0 && Motion.Allowed)
            {
                (open, openedAt) = (0, DateTime.UtcNow);
                frames.Start();
            }
            // In the order they lie: what runs on the left, machines in the middle, containers on the right.
            watched = [.. now.OrderBy(w => w.Side)];
            var most = places.Count;
            places = Plumage.Places(now.Count);
            taken = Plumage.Taken(places, now.Count);
            var bad = now.Count(w => w.Level is "warn" or "crit" or "down");
            AutomationProperties.SetName(this, Text.Count(now.Count, "thing") + " watched, " + (bad == 0 ? "all fine" : bad + " in trouble"));
            if (places.Count != most) InvalidateMeasure();
            Pick(-1);
            InvalidateVisual();
        }

        void Unfold()
        {
            var t = Math.Clamp((DateTime.UtcNow - openedAt) / Unfolding, 0, 1);
            open = 1 - Math.Pow(1 - t, 4);
            if (t >= 1) frames.Stop();
            InvalidateVisual();
        }

        protected override void OnDetachedFromVisualTree(VisualTreeAttachmentEventArgs e)
        {
            base.OnDetachedFromVisualTree(e);
            frames.Stop();
            open = 1;
        }

        protected override Size MeasureOverride(Size available)
        {
            var reach = Plumage.Reach(places);
            var (across, high) = (2 * (reach * 0.955 + 22), reach * 1.02 + 20 + 34);
            var width = Math.Min(double.IsInfinity(available.Width) ? 460 : available.Width, 520);
            Unit = width / across;
            Root = new(width / 2, (reach * 1.02 + 20) * Unit);
            return new Size(width, Math.Ceiling(high * Unit));
        }

        protected override Size ArrangeOverride(Size size)
        {
            Root = new(size.Width / 2, Root.Y);
            return size;
        }

        protected override void OnPointerMoved(PointerEventArgs e)
        {
            base.OnPointerMoved(e);
            Pick(Nearest(e.GetPosition(this)));
        }

        protected override void OnPointerExited(PointerEventArgs e)
        {
            base.OnPointerExited(e);
            Pick(-1);
        }

        protected override void OnPointerReleased(PointerReleasedEventArgs e)
        {
            base.OnPointerReleased(e);
            if (e.InitialPressMouseButton != MouseButton.Left || Nearest(e.GetPosition(this)) is not (>= 0 and var at)) return;
            e.Handled = true;
            Open?.Invoke(watched[at]);
        }

        protected override void OnKeyDown(KeyEventArgs e)
        {
            base.OnKeyDown(e);
            if (watched.Count == 0) return;
            var to = e.Key switch
            {
                Key.Left => picked <= 0 ? watched.Count - 1 : picked - 1,
                Key.Right => (picked + 1) % watched.Count,
                Key.Escape => -1,
                _ => -2,
            };
            if (to > -2) Pick(to);
            else if (e.Key is Key.Enter or Key.Space && picked >= 0) Open?.Invoke(watched[picked]);
            else return;
            e.Handled = true;
        }

        protected override void OnLostFocus(FocusChangedEventArgs e)
        {
            base.OnLostFocus(e);
            Pick(-1);
        }

        int Nearest(Avalonia.Point p)
        {
            var (best, near) = (-1, 24 * Unit);
            for (var i = 0; i < taken.Count; i++)
            {
                var d = taken[i].At() * Unit + Root - p;
                if (Math.Sqrt(d.X * d.X + d.Y * d.Y) is var far && far < near) (best, near) = (i, far);
            }
            return best;
        }

        void Pick(int i)
        {
            if (i == picked) return;
            picked = i;
            Picked?.Invoke(i < 0 ? null : watched[i], i < 0 ? default : taken[i].At() * Unit + Root);
            InvalidateVisual();
        }

        public override void Render(DrawingContext c)
        {
            c.DrawRectangle(Brushes.Transparent, null, new Rect(Bounds.Size)); // so all of it feels the pointer
            var lit = taken.Select((p, i) => (Place: p, Item: watched[i], Index: i)).ToList();
            foreach (var p in places.Except(taken)) Draw(c, p, null, false);
            foreach (var (p, w, _) in lit) Stem(c, p, w.Level);
            foreach (var (p, w, i) in lit.OrderBy(l => l.Place.Radius).Reverse()) if (i != picked) Draw(c, p, w.Level, false);
            if (picked >= 0) Draw(c, taken[picked], watched[picked].Level, true);
        }

        void Stem(DrawingContext c, Plumage.Place p, string level)
        {
            var color = Palette.ColorFor(level);
            var end = p.At(open) * Unit;
            c.DrawLine(new ImmutablePen(new ImmutableSolidColorBrush(color, level is "warn" or "crit" or "down" ? 0.5 : 0.18), 1), Root, Root + end * 0.96);
        }

        void Draw(DrawingContext c, Plumage.Place p, string? level, bool big)
        {
            var bad = level is "warn" or "crit" or "down";
            var scale = p.Scale * Unit * (big ? 1.55 : bad ? 1.2 : 1);
            var at = Root + p.At(open) * Unit;
            using var _ = c.PushTransform(Matrix.CreateTranslation(-Heart.X, -Heart.Y) * Matrix.CreateScale(scale, scale) *
                Matrix.CreateRotation(p.Angle * open * Math.PI / 180) * Matrix.CreateTranslation(at.X, at.Y));
            if (level is null)
            {
                c.DrawGeometry(Palette.Surface3, null, Shape);
                c.DrawGeometry(Palette.Surface1, null, Inner);
                return;
            }
            var color = Palette.ColorFor(level);
            if (bad || big) c.DrawGeometry(null, new ImmutablePen(new ImmutableSolidColorBrush(color, 0.35), 7), Shape); // not by colour alone
            var tip = level == "ok" ? Palette.SkyColor : Eye.Blend(color, Colors.White, 0.25);
            c.DrawGeometry(new ImmutableLinearGradientBrush([new ImmutableGradientStop(0, tip), new ImmutableGradientStop(1, color)],
                startPoint: new RelativePoint(0.5, 0, RelativeUnit.Relative), endPoint: new RelativePoint(0.5, 1, RelativeUnit.Relative)), null, Shape);
            c.DrawGeometry(new ImmutableSolidColorBrush(Eye.Blend(color, Palette.CanvasColor, 0.78)), null, Inner);
            if (level == "unknown")
            {
                c.DrawGeometry(null, new ImmutablePen(Palette.InkSubtle, 2.4, lineCap: PenLineCap.Round), Lid); // shut
                return;
            }
            c.DrawEllipse(new ImmutableSolidColorBrush(tip), null, new Avalonia.Point(54, 60), 7, 8.5);
            c.DrawEllipse(Palette.Canvas, null, new Avalonia.Point(54, 61), 3.6, 4.4);
            c.DrawEllipse(Palette.Ink, null, new Avalonia.Point(56, 57), 1.7, 1.7);
        }
    }
}
