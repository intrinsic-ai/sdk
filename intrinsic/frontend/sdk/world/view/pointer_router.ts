// Copyright 2026 Intrinsic Innovation LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

/**
 * @file Routes the pointer and keyboard input of a canvas to the parts of a
 * view that react to it, e.g. the camera controls, picking, the transform
 * controls and the active user input mode.
 */

/**
 * The priorities of the handlers of a view's input. Handlers with a higher
 * priority are asked first. Handlers may use other numbers to sit in between.
 */
export const PointerPriority = {
  /** The camera controls (orbit, pan, zoom). */
  CAMERA: 0,
  /** Hover and click picking of scene nodes. */
  PICKING: 100,
  /** Controls in the scene, e.g. the transform controls. */
  CONTROLS: 200,
  /** The active user input mode, e.g. the measurement tool. */
  MODE: 300,
} as const;

/** How a handler responds to a `pointerdown`. */
export enum PointerClaim {
  /** The handler doesn't want the gesture. Lower priorities are asked next. */
  NONE,
  /**
   * The handler captures the gesture: it receives the rest of the gesture's
   * pointer events, and no other handler does. If the pointer is released
   * without moving (see `CLICK_DISTANCE_THRESHOLD_PX`), the gesture is still
   * offered as a click.
   */
  CAPTURE,
  /** Like `CAPTURE`, but the gesture is never offered as a click. */
  CAPTURE_EXCLUSIVE,
}

/**
 * Something that reacts to the input of a view, e.g. the camera controls,
 * picking, the transform controls or a user input mode. Register it with the
 * view's `PointerRouter`.
 *
 * All methods are optional. Methods that return a boolean return whether they
 * consumed the event: consumed events aren't offered to handlers with a lower
 * priority.
 */
export interface PointerHandler {
  /**
   * Offered a `pointerdown`, in priority order, until a handler claims the
   * gesture that it starts.
   */
  onPointerDown?(event: PointerEvent): PointerClaim;
  /** A pointer move during a gesture that this handler captured. */
  onPointerMove?(event: PointerEvent): void;
  /** The end of a gesture that this handler captured. */
  onPointerUp?(event: PointerEvent): void;
  /**
   * A gesture that this handler captured ended without a `pointerup`, e.g.
   * because the browser cancelled the pointer.
   */
  onPointerCancel?(event: PointerEvent): void;
  /** A pointer move while no handler captured the pointer. */
  onHover?(event: PointerEvent): boolean;
  /**
   * The pointer was pressed and released without moving, and the gesture
   * wasn't captured exclusively. Receives the `pointerup` event.
   */
  onClick?(event: PointerEvent): boolean;
  /**
   * A wheel event. During a captured gesture, only offered to the handler that
   * captured it.
   */
  onWheel?(event: WheelEvent): boolean;
  /**
   * A `keydown` on the element (which requires it to have focus). Offered to
   * the handler that captured the current gesture first, if any.
   */
  onKeyDown?(event: KeyboardEvent): boolean;
  /** Like `onKeyDown`, but for `keyup`. */
  onKeyUp?(event: KeyboardEvent): boolean;
}

/**
 * The maximum distance (in CSS pixels) that the pointer may move between
 * `pointerdown` and `pointerup` for the gesture to count as a click.
 */
export const CLICK_DISTANCE_THRESHOLD_PX = 5;

interface Registration {
  readonly handler: PointerHandler;
  readonly priority: number;
}

/** The pointer gesture in progress, from `pointerdown` to `pointerup`. */
interface Gesture {
  readonly pointerId: number;
  readonly startX: number;
  readonly startY: number;
  /** The handler that captured the gesture, if any. */
  owner?: PointerHandler;
  /** Whether the gesture can still be offered as a click. */
  canClick: boolean;
}

/**
 * Routes the pointer and keyboard events of an element (typically a view's
 * canvas) to the registered `PointerHandler`s, so that each gesture is handled
 * by one handler only.
 *
 * - On `pointerdown`, the handlers are asked in priority order whether they
 *   claim the gesture. The first that does captures the pointer and receives
 *   the rest of the gesture exclusively, even outside the element.
 * - Pointer moves outside of captured gestures are offered as hovers, and
 *   presses that are released without moving as clicks, in priority order
 *   until a handler consumes them.
 * - Wheel and key events go to the handler that captured the current gesture,
 *   or else are offered in priority order. Keys require the element to have
 *   focus (e.g. a canvas with a `tabindex`).
 *
 * The router also suppresses the browser's context menu on the element, since
 * right-dragging is used for camera controls.
 */
export class PointerRouter {
  private readonly registrations: Registration[] = [];
  private gesture?: Gesture;
  private readonly abortController = new AbortController();

  constructor(private readonly element: HTMLElement) {
    const listen = <K extends keyof HTMLElementEventMap>(
      type: K,
      listener: (event: HTMLElementEventMap[K]) => void,
      options: AddEventListenerOptions = {},
    ) => {
      element.addEventListener(type, listener, {
        ...options,
        signal: this.abortController.signal,
      });
    };
    listen('pointerdown', (e) => {
      this.handlePointerDown(e);
    });
    listen('pointermove', (e) => {
      this.handlePointerMove(e);
    });
    listen('pointerup', (e) => {
      this.handlePointerUp(e);
    });
    listen('pointercancel', (e) => {
      this.cancelGesture(e);
    });
    listen('lostpointercapture', (e) => {
      this.cancelGesture(e);
    });
    // Not passive, so that handlers can prevent the page from scrolling.
    listen(
      'wheel',
      (e) => {
        this.handleWheel(e);
      },
      {passive: false},
    );
    listen('keydown', (e) => {
      this.handleKey(e, (handler) => handler.onKeyDown?.(e) ?? false);
    });
    listen('keyup', (e) => {
      this.handleKey(e, (handler) => handler.onKeyUp?.(e) ?? false);
    });
    listen('contextmenu', (e) => {
      e.preventDefault();
    });
  }

  /**
   * Registers `handler` with the given priority (see `PointerPriority`).
   * Among handlers with the same priority, the one registered first is asked
   * first.
   *
   * @returns A function that unregisters the handler. If the handler captured
   *     the current gesture, the rest of the gesture is ignored.
   */
  register(handler: PointerHandler, priority: number): () => void {
    const registration: Registration = {handler, priority};
    const index = this.registrations.findIndex((r) => r.priority < priority);
    if (index === -1) {
      this.registrations.push(registration);
    } else {
      this.registrations.splice(index, 0, registration);
    }
    return () => {
      this.unregister(registration);
    };
  }

  /** Removes the router's event listeners and all handlers. */
  dispose() {
    this.abortController.abort();
    this.endGesture();
    this.registrations.length = 0;
  }

  private unregister(registration: Registration) {
    const index = this.registrations.indexOf(registration);
    if (index === -1) return;
    this.registrations.splice(index, 1);
    if (this.gesture?.owner === registration.handler) {
      // Nobody is left to finish the gesture.
      this.endGesture();
    }
  }

  private handlePointerDown(e: PointerEvent) {
    // Ignore additional pointers (e.g. a second finger) during a gesture.
    if (this.gesture) return;
    const gesture: Gesture = {
      pointerId: e.pointerId,
      startX: e.clientX,
      startY: e.clientY,
      canClick: true,
    };
    this.gesture = gesture;
    for (const {handler} of [...this.registrations]) {
      const claim = handler.onPointerDown?.(e) ?? PointerClaim.NONE;
      if (claim === PointerClaim.NONE) continue;
      gesture.owner = handler;
      gesture.canClick = claim === PointerClaim.CAPTURE;
      // Keep receiving the gesture's events outside of the element.
      this.element.setPointerCapture(e.pointerId);
      return;
    }
  }

  private handlePointerMove(e: PointerEvent) {
    const gesture = this.gesture;
    if (gesture?.pointerId === e.pointerId) {
      if (movedTooFar(gesture, e)) {
        gesture.canClick = false;
      }
      if (gesture.owner) {
        gesture.owner.onPointerMove?.(e);
        return;
      }
    }
    this.offer((handler) => handler.onHover?.(e) ?? false);
  }

  private handlePointerUp(e: PointerEvent) {
    const gesture = this.gesture;
    if (gesture?.pointerId !== e.pointerId) return;
    this.endGesture();
    gesture.owner?.onPointerUp?.(e);
    if (gesture.canClick && !movedTooFar(gesture, e)) {
      this.offer((handler) => handler.onClick?.(e) ?? false);
    }
  }

  private cancelGesture(e: PointerEvent) {
    const gesture = this.gesture;
    if (gesture?.pointerId !== e.pointerId) return;
    this.endGesture();
    gesture.owner?.onPointerCancel?.(e);
  }

  private handleWheel(e: WheelEvent) {
    const owner = this.gesture?.owner;
    if (owner) {
      owner.onWheel?.(e);
      return;
    }
    this.offer((handler) => handler.onWheel?.(e) ?? false);
  }

  private handleKey(
    e: KeyboardEvent,
    consume: (handler: PointerHandler) => boolean,
  ) {
    const owner = this.gesture?.owner;
    if (owner && consume(owner)) return;
    this.offer((handler) => handler !== owner && consume(handler));
  }

  /** Offers an event to the handlers in priority order until one consumes it. */
  private offer(consume: (handler: PointerHandler) => boolean) {
    for (const {handler} of [...this.registrations]) {
      if (consume(handler)) return;
    }
  }

  /** Forgets the current gesture and releases its pointer capture. */
  private endGesture() {
    const gesture = this.gesture;
    if (!gesture) return;
    this.gesture = undefined;
    if (this.element.hasPointerCapture(gesture.pointerId)) {
      this.element.releasePointerCapture(gesture.pointerId);
    }
  }
}

function movedTooFar(gesture: Gesture, e: PointerEvent): boolean {
  return (
    Math.hypot(e.clientX - gesture.startX, e.clientY - gesture.startY) >
    CLICK_DISTANCE_THRESHOLD_PX
  );
}
