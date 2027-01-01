using Avalonia;
using Avalonia.Automation;
using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Media;
using Avalonia.Media.Immutable;
using Avalonia.Threading;

namespace Argus.Desktop.Controls;

/// <summary>Where the feathers of the tail are. The phone app has the same (FeatherView.kt).</summary>
public static class Plumage
{
    const double Span = 172;

    // Nine in the innermost, a hundred in all, in units of the icon.
    static readonly (double Radius, int Feathers, double Scale)[] Rings = [(102, 9, 0.60), (152, 14, 0.61), (202, 20, 0.62), (252, 26, 0.63), (302, 31, 0.64)];

    public readonly record struct Place(double Radius, double Angle, double Scale)
    {
        /// <summary>Its eye, seen from where all feathers start.</summary>
        public Avalonia.Point At() => At(Angle);

        /// <summary>The same with the feather at another angle, as while the tail opens or sways.</summary>
        public Avalonia.Point At(double angle)
        {
            var (sin, cos) = Math.SinCos(angle * Math.PI / 180);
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
            for (var i = 0; i < feathers; i++)
                all.Add(new(radius, Span * ((i + 0.5) / feathers - 0.5), scale));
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
/// colour of how it is, and grey ones for what may still come. They open like a
/// peacock's tail, look at the pointer, blink now and then, and sway when time
/// is dragged along.
/// </summary>
public sealed class FeatherView : Panel
{
    readonly Ground ground = new() { IsHitTestVisible = false, CacheMode = new BitmapCache() };
    readonly Feathers feathers = new();
    readonly Eye eye = new() { IsHitTestVisible = false };
    readonly Callout callout = new() { IsHitTestVisible = false, IsVisible = false };

    public FeatherView()
    {
        Children.AddRange([ground, feathers, eye, callout]);
        feathers.Picked += (w, at) =>
        {
            callout.IsVisible = w is not null;
            if (w is null)
                return;
            callout.Show(w);
            callout.At = at;
            InvalidateMeasure();
        };
        feathers.Arranged += ground.Show;
    }

    /// <summary>Called when a feather is chosen.</summary>
    public Action<Watched>? Open
    {
        set => feathers.Open = value;
    }

    public string Level
    {
        set => eye.Level = value;
    }

    /// <summary>Whether nobody was looking.</summary>
    public bool Asleep
    {
        set => eye.Asleep = value;
    }

    /// <param name="news">Whether what changed has just happened, and not only in a look back.</param>
    public void Show(IReadOnlyList<Watched> watched, bool news = true)
    {
        if (feathers.Show(watched, news) is { } at)
            eye.Glance(feathers.TranslatePoint(at, eye) ?? default);
    }

    /// <summary>Points at the feather that something happened to, or at none.</summary>
    public void Tell(Happening? news)
    {
        if (feathers.Tell(news) is { } at)
            eye.Glance(feathers.TranslatePoint(at, eye) ?? default);
    }

    /// <summary>Has all eyes look at something else than the pointer, or no longer.</summary>
    public void Watch(Avalonia.Point? at) => feathers.Watch(at);

    /// <summary>Has all eyes look at one feather, which beats while what it stands for is being started. Or at none.</summary>
    public void Wake(string? key) => feathers.Wake(key);

    /// <summary>Makes the feathers sway, as time rushes past.</summary>
    public void Push(double wind) => feathers.Push(wind);

    protected override Size MeasureOverride(Size available)
    {
        feathers.Measure(available);
        var size = feathers.DesiredSize;
        ground.Measure(size);
        eye.Measure(size);
        callout.Measure(new Size(Math.Min(300, size.Width), double.PositiveInfinity));
        return size;
    }

    protected override Size ArrangeOverride(Size size)
    {
        feathers.Arrange(new Rect(size));
        ground.Arrange(new Rect(size));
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
        readonly TextBlock name = Ui.Label("", "", Palette.Ink),
            note = Ui.Label("", "small", wrap: true);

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
            note.Text = Text.Note(w.Note);
            note.Foreground = w.Bad ? Palette.ForLevel(w.Level) : Palette.InkSubtle;
        }
    }

    // The launcher icon's shapes, in its own coordinates.
    static readonly Geometry Shape = Geometry.Parse("M54,26C72,40 76,56 70,68C65,78 43,78 38,68C32,56 36,40 54,26Z");
    static readonly Geometry Inner = Geometry.Parse("M54,40C64,49 66,58 62,66C59,72 49,72 46,66C42,58 44,49 54,40Z");
    static readonly Geometry Lid = Geometry.Parse("M48,59C50,64 58,64 60,59");
    static readonly Avalonia.Point Heart = new(54, 56);

    static Matrix Lay(Plumage.Place p, double angle, double scale, Avalonia.Point at) =>
        Matrix.CreateTranslation(-Heart.X, -Heart.Y)
        * Matrix.CreateScale(scale, scale)
        * Matrix.CreateRotation(angle * Math.PI / 180)
        * Matrix.CreateTranslation(at.X, at.Y);

    /// <summary>The free places. They never move, so they are drawn once.</summary>
    sealed class Ground : Control
    {
        List<Plumage.Place> free = [];
        double unit;
        Avalonia.Point root;

        public void Show(List<Plumage.Place> places, double scale, Avalonia.Point start)
        {
            if (scale == unit && start == root && places.SequenceEqual(free))
                return;
            (free, unit, root) = (places, scale, start);
            InvalidateVisual();
        }

        public override void Render(DrawingContext c)
        {
            foreach (var p in free)
                Draw(c, p, p.Angle, unit, root);
        }

        public static void Draw(DrawingContext c, Plumage.Place p, double angle, double unit, Avalonia.Point root)
        {
            using var _ = c.PushTransform(Lay(p, angle, p.Scale * unit, root + p.At(angle) * unit));
            c.DrawGeometry(Palette.Surface3, null, Shape);
            c.DrawGeometry(Palette.Surface1, null, Inner);
        }
    }

    /// <summary>What belongs to a level. Made once, so drawing leaves nothing to clean up.</summary>
    sealed class Skin
    {
        static readonly PerLook<Dictionary<string, Skin>> Made = new(() => []);

        public readonly bool Bad,
            Shut;
        public readonly IImmutableBrush Fan,
            Core,
            Iris;
        public readonly IPen Halo,
            Stem;
        public readonly Color Color;

        Skin(string level)
        {
            (Bad, Shut, Color) = (level is "warn" or "crit" or "down", level == "unknown", Palette.ColorFor(level));
            var tip = level == "ok" ? Palette.SkyColor : Eye.Blend(Color, Colors.White, 0.25);
            Fan = new ImmutableLinearGradientBrush(
                [new ImmutableGradientStop(0, tip), new ImmutableGradientStop(1, Color)],
                startPoint: new RelativePoint(0.5, 0, RelativeUnit.Relative),
                endPoint: new RelativePoint(0.5, 1, RelativeUnit.Relative)
            );
            Core = new ImmutableSolidColorBrush(Eye.Blend(Color, Palette.CanvasColor, 0.78));
            Iris = new ImmutableSolidColorBrush(tip);
            Halo = new ImmutablePen(new ImmutableSolidColorBrush(Color, 0.35), 7);
            Stem = new ImmutablePen(new ImmutableSolidColorBrush(Color, Bad ? 0.5 : 0.18), 1);
        }

        /// <summary>Null for a place nobody uses.</summary>
        public static Skin? Of(string level) =>
            level == "none" ? null
            : Made.Value.TryGetValue(level, out var s) ? s
            : Made.Value[level] = new Skin(level);
    }

    sealed class Feather(Plumage.Place place, Watched item)
    {
        public readonly Plumage.Place Place = place;
        public Watched Item = item;
        public Skin? Skin = Skin.Of(item.Level),
            Before;
        public double Mix = 1; // from Before to Skin
        public double Flare = -1; // for how long it has drawn attention, or -1
        public double Scale => Skin is { Bad: true } ? 1.2 : 1;
        public double ScaleBefore => Before is { Bad: true } ? 1.2 : 1;
    }

    sealed class Feathers : Control
    {
        const double Opening = 0.75,
            Later = 0.07,
            Rattling = 0.6; // of each ring, between two of them, and at the end
        const double Turning = 0.28,
            Flaring = 1.1,
            Waving = 1.0,
            Blinking = 0.17;

        readonly Frames frames;
        readonly DispatcherTimer waves;
        TopLevel? window;
        IReadOnlyList<Watched> watched = [];
        List<Plumage.Place> places = Plumage.Places(0);
        List<Feather> lit = [];
        int picked = -1;
        double opened = double.PositiveInfinity; // for how long the tail has been opening
        double wave = double.PositiveInfinity; // for how long a wave of blinking has been going
        double lean,
            leaning; // how far the outermost feathers have swayed, in degrees, and how fast
        Avalonia.Point? wanted,
            set; // what the eyes look at, and what they were told to
        string? waking; // the key of what is being started
        Avalonia.Point look;
        double gaze; // from straight ahead to right at it

        public event Action<Watched?, Avalonia.Point>? Picked;
        public event Action<List<Plumage.Place>, double, Avalonia.Point>? Arranged;
        public Action<Watched>? Open { get; set; }
        public double Unit { get; private set; }

        /// <summary>Where all feathers start.</summary>
        public Avalonia.Point Root { get; private set; }

        public Feathers()
        {
            Focusable = true;
            Cursor = new Cursor(StandardCursorType.Hand);
            frames = new Frames(Step);
            waves = new DispatcherTimer(TimeSpan.FromSeconds(12), DispatcherPriority.Background, (_, _) => Wave()) { IsEnabled = false };
            waves.Stop();
        }

        /// <returns>Where the worst news is, if there are any.</returns>
        public Avalonia.Point? Show(IReadOnlyList<Watched> now, bool news)
        {
            // In the order they lie: what runs on the left, machines in the middle, containers on the right.
            List<Watched> next = [.. now.OrderBy(w => w.Side)];
            if (watched.SequenceEqual(next))
                return null;
            var same = watched.Select(w => w.Key).SequenceEqual(next.Select(w => w.Key));
            if (watched.Count == 0 && Motion.Allowed)
            {
                opened = 0;
                frames.Start();
            }
            watched = next;
            Feather? worst = null;
            if (same)
            {
                for (var i = 0; i < lit.Count; i++)
                    if (Turn(lit[i], next[i], news))
                        worst = lit[i];
            }
            else
            {
                var most = places.Count;
                places = Plumage.Places(next.Count);
                lit = Plumage.Taken(places, next.Count).Zip(next, (p, w) => new Feather(p, w)).ToList();
                Pick(-1);
                if (places.Count != most)
                    InvalidateMeasure();
                Arranged?.Invoke([.. places.Except(lit.Select(f => f.Place))], Unit, Root);
            }
            var bad = next.Count(w => w.Bad);
            AutomationProperties.SetName(
                this,
                Text.Count(next.Count(w => w.Level != "none"), "thing") + " watched, " + (bad == 0 ? "all fine" : bad + " in trouble")
            );
            if (picked >= 0)
                Picked?.Invoke(watched[picked], At(lit[picked]));
            InvalidateVisual();
            return worst is null ? null : At(worst);
        }

        // Returns whether it is news that it got worse.
        bool Turn(Feather f, Watched now, bool news)
        {
            var before = f.Item;
            f.Item = now;
            if (now.Level == before.Level)
                return false;
            (f.Before, f.Skin, f.Mix) = (f.Skin, Skin.Of(now.Level), Motion.Allowed ? 0 : 1);
            if (news && Motion.Allowed && (now.Bad || before.Bad))
                f.Flare = 0;
            frames.Start();
            return news && now.Bad && !before.Bad;
        }

        public Avalonia.Point? Tell(Happening? news)
        {
            var i = news is null ? -1 : lit.FindIndex(f => f.Item.Key == news.Key && f.Skin is not null);
            Pick(i);
            if (i < 0)
                return null;
            Picked?.Invoke(watched[i] with { Note = news!.Says }, At(lit[i]));
            if (Motion.Allowed)
                lit[i].Flare = 0;
            frames.Start();
            return At(lit[i]);
        }

        public void Watch(Avalonia.Point? at)
        {
            if (!Motion.Allowed)
                return;
            (set, wanted) = (at, at);
            frames.Start();
        }

        public void Wake(string? key)
        {
            if (key == waking || !Motion.Allowed)
                return;
            waking = key;
            wanted = set;
            frames.Start();
        }

        public void Push(double wind)
        {
            if (!Motion.Allowed)
                return;
            leaning = Math.Clamp(leaning + wind, -70, 70);
            frames.Start();
        }

        void Wave()
        {
            waves.Interval = TimeSpan.FromSeconds(9 + Random.Shared.NextDouble() * 12);
            if (window is not Avalonia.Controls.Window { IsActive: true })
                return; // nobody is looking
            wave = 0;
            frames.Start();
        }

        // Runs only while something moves.
        bool Step(double seconds)
        {
            opened += seconds;
            wave += seconds;
            // A spring: the tail swings back after every push.
            leaning += (-70 * lean - 7.5 * leaning) * seconds;
            lean += leaning * seconds;
            var swings = Math.Abs(lean) > 0.02 || Math.Abs(leaning) > 0.2;
            if (!swings)
                (lean, leaning) = (0, 0);
            var moves = swings || opened < Opened || wave < Waving + Blinking;
            foreach (var f in lit)
            {
                if (waking is not null && f.Item.Key == waking)
                {
                    wanted = At(f);
                    if (f.Flare < 0)
                        f.Flare = 0;
                }
                if (f.Mix < 1)
                    f.Mix = Math.Min(1, f.Mix + seconds / Turning);
                if (f.Flare >= 0 && (f.Flare += seconds) > Flaring)
                    f.Flare = -1;
                moves |= f.Mix < 1 || f.Flare >= 0;
            }
            if (wanted is { } to)
            {
                look = gaze < 0.05 ? to : look + (to - look) * Math.Min(1, seconds * 14);
                gaze += (1 - gaze) * Math.Min(1, seconds * 8);
                moves |= gaze < 0.99 || Math.Abs(to.X - look.X) + Math.Abs(to.Y - look.Y) > 0.5;
            }
            else
            {
                gaze -= gaze * Math.Min(1, seconds * 5);
                if (gaze < 0.02)
                    gaze = 0;
                moves |= gaze > 0;
            }
            InvalidateVisual();
            return moves;
        }

        double Opened => Opening + Later * (places.Count > 0 ? Ring(places[^1]) : 0) + Rattling;

        static double Ring(Plumage.Place p) => (p.Radius - 102) / 50;

        // Where a feather is right now: the tail opens from the inside out, shakes a little, and sways.
        double Angle(Plumage.Place p)
        {
            var angle = p.Angle;
            if (opened < Opened)
            {
                var t = Math.Clamp((opened - Later * Ring(p)) / Opening, 0, 1) - 1;
                angle *= 1 + 2.2 * t * t * t + 1.2 * t * t; // a little too far, and back
                var end = opened - (Opened - Rattling);
                if (end > 0)
                    angle += 0.9 * Math.Sin(end * 70 + p.Radius) * Math.Exp(-7 * end) * (p.Radius / 302);
            }
            return angle + lean * p.Radius / 302;
        }

        Avalonia.Point At(Feather f) => Root + f.Place.At() * Unit;

        protected override void OnAttachedToVisualTree(VisualTreeAttachmentEventArgs e)
        {
            base.OnAttachedToVisualTree(e);
            window = TopLevel.GetTopLevel(this);
            if (window is null || !Motion.Allowed)
                return;
            window.PointerMoved += Follow;
            window.PointerExited += Rest;
            waves.Start();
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
            waves.Stop();
            (opened, wave, lean, leaning, gaze, wanted) = (double.PositiveInfinity, double.PositiveInfinity, 0, 0, 0, null);
        }

        void Follow(object? sender, PointerEventArgs e)
        {
            wanted = set ?? e.GetPosition(this);
            frames.Start();
        }

        void Rest(object? sender, PointerEventArgs e)
        {
            wanted = set;
            frames.Start();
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
            Arranged?.Invoke([.. places.Except(lit.Select(f => f.Place))], Unit, Root);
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
            if (e.InitialPressMouseButton != MouseButton.Left || Nearest(e.GetPosition(this)) is not (>= 0 and var at))
                return;
            e.Handled = true;
            Open?.Invoke(watched[at]);
        }

        protected override void OnKeyDown(KeyEventArgs e)
        {
            base.OnKeyDown(e);
            if (watched.Count == 0)
                return;
            var to = e.Key switch
            {
                Key.Left => picked <= 0 ? watched.Count - 1 : picked - 1,
                Key.Right => (picked + 1) % watched.Count,
                Key.Escape when picked >= 0 => -1, // or else it is for the page
                _ => -2,
            };
            if (to > -2)
                Pick(to);
            else if (e.Key is Key.Enter or Key.Space && picked >= 0)
                Open?.Invoke(watched[picked]);
            else
                return;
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
            for (var i = 0; i < lit.Count; i++)
            {
                var d = At(lit[i]) - p;
                if (Math.Sqrt(d.X * d.X + d.Y * d.Y) is var far && far < near)
                    (best, near) = (i, far);
            }
            return best;
        }

        void Pick(int i)
        {
            if (i == picked)
                return;
            picked = i;
            Picked?.Invoke(i < 0 ? null : watched[i], i < 0 ? default : At(lit[i]));
            InvalidateVisual();
        }

        public override void Render(DrawingContext c)
        {
            c.DrawRectangle(Brushes.Transparent, null, new Rect(Bounds.Size)); // so all of it feels the pointer
            foreach (var f in lit)
                if (f.Skin is { } skin)
                    c.DrawLine(skin.Stem, Root, Root + f.Place.At(Angle(f.Place)) * Unit * 0.96);
            // The outer ones lie behind the inner ones.
            for (var ring = 1; ring >= 0; ring--) // first what is well, so that trouble is never covered
            for (var i = lit.Count - 1; i >= 0; i--)
                if (i != picked && (lit[i].Skin is { Bad: true } ? 0 : 1) == ring)
                    Draw(c, lit[i], false);
            if (picked >= 0)
                Draw(c, lit[picked], true);
        }

        void Draw(DrawingContext c, Feather f, bool big)
        {
            var angle = Angle(f.Place);
            var at = Root + f.Place.At(angle) * Unit;
            var scale = f.Place.Scale * Unit * (big ? 1.55 : f.ScaleBefore + (f.Scale - f.ScaleBefore) * f.Mix);
            if (f.Flare >= 0)
            {
                scale *= 1 + (f.Item.Key == waking ? 0.45 : 1.1) * Math.Exp(-4.5 * f.Flare) * Math.Sin(9 * f.Flare);
                var t = f.Flare / Flaring;
                var color = (f.Skin ?? f.Before)?.Color ?? Palette.GreyColor;
                c.DrawEllipse(
                    null,
                    new ImmutablePen(new ImmutableSolidColorBrush(color, 0.7 * (1 - t)), 2 * (1 - t) + 0.5),
                    at,
                    (12 + 46 * Math.Sqrt(t)) * Unit,
                    (12 + 46 * Math.Sqrt(t)) * Unit
                );
            }
            using var _ = c.PushTransform(Lay(f.Place, angle, scale, at));
            if (f.Mix < 1)
            {
                using (c.PushOpacity(1 - f.Mix))
                    Dress(c, f, f.Before, angle, at, big);
                using (c.PushOpacity(f.Mix))
                    Dress(c, f, f.Skin, angle, at, big);
            }
            else
                Dress(c, f, f.Skin, angle, at, big);
        }

        void Dress(DrawingContext c, Feather f, Skin? skin, double angle, Avalonia.Point at, bool big)
        {
            if (skin is null)
            {
                c.DrawGeometry(Palette.Surface3, null, Shape);
                c.DrawGeometry(Palette.Surface1, null, Inner);
                return;
            }
            if (skin.Bad || big)
                c.DrawGeometry(null, skin.Halo, Shape); // not by colour alone
            c.DrawGeometry(skin.Fan, null, Shape);
            c.DrawGeometry(skin.Core, null, Inner);
            if (skin.Shut)
            {
                c.DrawGeometry(null, Asleep, Lid);
                return;
            }
            // Its own part of a wave that runs through the tail from left to right.
            var blink = (wave - (f.Place.Angle / 172 + 0.5) * Waving) / Blinking;
            var open = blink is > 0 and < 1 ? Math.Abs(Math.Cos(blink * Math.PI)) : 1;
            var (x, y) = Look(angle, at);
            c.DrawEllipse(skin.Iris, null, new Avalonia.Point(54 + x, 60 + y), 7, Math.Max(0.8, 8.5 * open));
            c.DrawEllipse(Palette.Canvas, null, new Avalonia.Point(54 + x * 1.7, 61 + y * 1.5), 3.6, Math.Max(0.4, 4.4 * open));
            if (open > 0.6)
                c.DrawEllipse(Palette.Ink, null, new Avalonia.Point(56 + x * 1.7, 57 + y * 1.5), 1.7, 1.7);
        }

        static IPen Asleep => new ImmutablePen(Palette.InkSubtle, 2.4, lineCap: PenLineCap.Round);

        // How far the pupil is off its middle, in the feather's own directions.
        (double X, double Y) Look(double angle, Avalonia.Point at)
        {
            if (gaze <= 0)
                return default;
            var to = look - at;
            var far = Math.Sqrt(to.X * to.X + to.Y * to.Y);
            if (far < 1)
                return default;
            var much = 2.8 * gaze * Math.Min(1, far / (60 * Unit)) / far;
            var (sin, cos) = Math.SinCos(-angle * Math.PI / 180);
            return ((to.X * cos - to.Y * sin) * much, (to.X * sin + to.Y * cos) * much);
        }
    }
}
