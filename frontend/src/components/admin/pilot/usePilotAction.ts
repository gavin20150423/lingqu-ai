import { inject, type InjectionKey } from 'vue'
import type { StepUpController } from '@/composables/useStepUp'

export const pilotAction: InjectionKey<StepUpController['run']> = Symbol('pilot-action')

export function usePilotAction(): StepUpController['run'] {
  // Standalone panels still go through the server's step-up middleware.
  return inject(pilotAction, action => action())
}
